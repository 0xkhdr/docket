package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"modernc.org/sqlite"
)

const backupManifest = "snapshot-v1.sha256"

// Backup creates a local directory snapshot of committed state. It requires a
// writable Store to reserve SQLite's writer, but performs no logical writes.
// Uncommitted staged/orphan Markdown is deliberately excluded: it may be
// incomplete and has no committed digest. It remains recoverable at the source.
// On error, a newly created destination may be incomplete and must not be used.
func (s *Store) Backup(ctx context.Context, destination string) error {
	return newSnapshotDirectory(ctx, s.root, destination, func(dst string) error {
		writer, err := s.db.Conn(ctx)
		if err != nil {
			return err
		}
		defer writer.Close()
		if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			return err
		}
		defer func() {
			if _, err := writer.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); err != nil {
				_ = writer.Raw(func(any) error { return driver.ErrBadConn })
			}
		}()

		// The online backup API needs a different source connection from the
		// one holding the write transaction. No cooperating writer can change
		// either authority until we finish copying the committed revisions.
		reader, err := openDatabase(s.root, "ro")
		if err != nil {
			return err
		}
		defer reader.Close()
		dbPath := filepath.Join(dst, databaseName)
		if err := snapshotSQLite(ctx, reader.db, dbPath); err != nil {
			return fmt.Errorf("snapshot SQLite: %w", err)
		}
		if err := copySnapshotDocuments(ctx, s.root, dst); err != nil {
			return err
		}
		root, err := os.OpenRoot(dst)
		if err != nil {
			return err
		}
		defer root.Close()
		hash := sha256.New()
		if err := readSnapshotFile(root, databaseName, func(f *os.File) error {
			_, err := io.Copy(hash, snapshotReader{ctx, f})
			return err
		}); err != nil {
			return err
		}
		return writeSnapshotFile(filepath.Join(dst, backupManifest), 0600, func(w io.Writer) error {
			_, err := fmt.Fprintf(w, "%x\n", hash.Sum(nil))
			return err
		})
	})
}

// Restore validates a Backup snapshot and copies its committed state to a new
// workspace directory. It never opens the source with SQLite or migrates it.
// On error, a newly created destination may be incomplete and must not be used.
func Restore(ctx context.Context, backupDir, destination string) error {
	return newSnapshotDirectory(ctx, backupDir, destination, func(dst string) error {
		root, err := os.OpenRoot(backupDir)
		if err != nil {
			return err
		}
		defer root.Close()
		var expected []byte
		if err := readSnapshotFile(root, backupManifest, func(f *os.File) error {
			b, err := io.ReadAll(io.LimitReader(f, sha256.Size*2+2))
			if err != nil {
				return err
			}
			if len(b) != sha256.Size*2+1 || b[len(b)-1] != '\n' {
				return errors.New("invalid snapshot manifest")
			}
			expected, err = hex.DecodeString(string(b[:len(b)-1]))
			return err
		}); err != nil {
			return fmt.Errorf("%w: %w", ErrIntegrity, err)
		}
		if err := readSnapshotFile(root, databaseName, func(f *os.File) error {
			return writeSnapshotFile(filepath.Join(dst, databaseName), 0600, func(w io.Writer) error {
				h := sha256.New()
				if _, err := io.Copy(io.MultiWriter(w, h), snapshotReader{ctx, f}); err != nil {
					return err
				}
				if !bytes.Equal(expected, h.Sum(nil)) {
					return fmt.Errorf("%w: snapshot database digest mismatch", ErrIntegrity)
				}
				return nil
			})
		}); err != nil {
			return err
		}
		return copySnapshotDocuments(ctx, backupDir, dst)
	})
}

func snapshotSQLite(ctx context.Context, db *sql.DB, path string) error {
	// Precreate with private permissions; SQLite opens this empty file in rw mode.
	if err := writeSnapshotFile(path, 0600, func(io.Writer) error { return nil }); err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	q := url.Values{"mode": {"rw"}, "_pragma": {"synchronous(FULL)"}}
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return conn.Raw(func(raw any) (err error) {
		b, err := raw.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		}).NewBackup(u.String())
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, b.Finish()) }()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			more, err := b.Step(128)
			if err != nil || !more {
				return err
			}
		}
	})
}

func copySnapshotDocuments(ctx context.Context, source, dst string) error {
	// Inspect only the private, standalone database, never a live source DB
	// or a backup's SQLite sidecars. immutable also prevents creating sidecars.
	u := url.URL{Scheme: "file", Path: filepath.Join(dst, databaseName), RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	identity, version, err := workspaceHeader(ctx, tx)
	if err != nil {
		return err
	}
	// v3 introduced this snapshot format. Older supported snapshots remain
	// restorable without mutating their source; writable Open migrates the copy.
	if identity != applicationID || version < 3 || version > schemaVersion {
		return fmt.Errorf("%w: unsupported snapshot database (application %x, schema %d)", ErrIntegrity, identity, version)
	}
	var check string
	if err := tx.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return fmt.Errorf("%w: SQLite integrity check: %s", ErrIntegrity, check)
	}
	var violation bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pragma_foreign_key_check)").Scan(&violation); err != nil {
		return err
	}
	if violation {
		return fmt.Errorf("%w: SQLite snapshot has broken references", ErrIntegrity)
	}

	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	rows, err := tx.QueryContext(ctx, `SELECT docket_id, kind, revision, path, sha256 FROM document_revisions`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var docketID, kind, path string
		var revision int
		var hash []byte
		if err := rows.Scan(&docketID, &kind, &revision, &path, &hash); err != nil {
			return err
		}
		parts := strings.Split(path, "/")
		local, err := filepath.Localize(path)
		key := sha256.Sum256([]byte(docketID))
		prefix := fmt.Sprintf("r%06d-", revision)
		validKey := managedDocumentKey(docketID, kind)
		if version == 3 {
			validKey = validateDocumentKey(docketID, kind) == nil
		}
		if err != nil || !validKey || revision <= 0 ||
			len(parts) != 6 || parts[0] != "documents" || parts[1] != "dockets" ||
			parts[2] != hex.EncodeToString(key[:]) || parts[3] != kind ||
			!strings.HasPrefix(parts[4], prefix) || len(parts[4]) == len(prefix) ||
			parts[5] != publishedMarkdown {
			return fmt.Errorf("%w: invalid committed revision path %q", ErrIntegrity, path)
		}
		err = readSnapshotFile(root, local, func(f *os.File) error {
			body, err := io.ReadAll(io.LimitReader(snapshotReader{ctx, f}, MaxDocumentBytes+1))
			if err != nil {
				return err
			}
			actual := sha256.Sum256(body)
			if len(body) > MaxDocumentBytes || !utf8.Valid(body) || !bytes.Equal(hash, actual[:]) {
				return fmt.Errorf("%w: invalid or changed Markdown at %q", ErrIntegrity, path)
			}
			out := filepath.Join(dst, local)
			if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
				return err
			}
			return writeSnapshotFile(out, 0400, func(w io.Writer) error {
				_, err := w.Write(body)
				return err
			})
		})
		if err != nil {
			return err
		}
	}
	return rows.Err()
}

// Snapshot paths are local and expected to stay under the caller's control;
// os.Root contains traversal, and the checks reject static symlinks and special
// files. This is not a sandbox for concurrent hostile filesystem mutation.
func readSnapshotFile(root *os.Root, path string, read func(*os.File) error) error {
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("%w: invalid snapshot directory %q: %v", ErrIntegrity, dir, err)
		}
	}
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: expected regular snapshot file %q: %v", ErrIntegrity, path, err)
	}
	f, err := root.Open(path)
	if err != nil {
		return fmt.Errorf("%w: open snapshot file %q: %w", ErrIntegrity, path, err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return fmt.Errorf("%w: snapshot file changed while opening %q: %v", ErrIntegrity, path, err)
	}
	return read(f)
}

type snapshotReader struct {
	ctx context.Context
	r   io.Reader
}

func (r snapshotReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func writeSnapshotFile(path string, mode os.FileMode, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	return errors.Join(write(f), f.Sync(), f.Close())
}

// Reserve the destination atomically without an overwrite-capable directory
// rename. Once reserved, never delete by path on failure: the path might no
// longer refer to the directory we created.
func newSnapshotDirectory(ctx context.Context, source, destination string, copy func(string) error) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if source == "" || destination == "" {
		return fmt.Errorf("%w: source and destination directories are required", ErrInvalid)
	}
	src, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	src, err = filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	dst, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil {
		return err
	}
	dst = filepath.Join(parent, filepath.Base(dst))
	if rel, err := filepath.Rel(src, dst); err == nil && filepath.IsLocal(rel) {
		return fmt.Errorf("%w: destination may not be inside the source", ErrInvalid)
	}
	if err := os.Mkdir(dst, 0700); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("destination %q may be incomplete; do not use it: %w", dst, err)
		}
	}()
	if err := copy(dst); err != nil {
		return err
	}
	if err := syncSnapshotDirectories(ctx, dst); err != nil {
		return err
	}
	if err := syncSnapshotDirectory(parent); err != nil {
		return err
	}
	return ctx.Err()
}

// Files are synced when written. Sync their directory entries from the leaves
// up so each directory is durable before its entry in the containing directory.
func syncSnapshotDirectories(ctx context.Context, dst string) error {
	var dirs []string
	if err := filepath.WalkDir(dst, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dst && !entry.IsDir() {
			return fmt.Errorf("snapshot destination %q is not a directory", dst)
		}
		if entry.IsDir() {
			dirs = append(dirs, path)
		}
		return ctx.Err()
	}); err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := syncSnapshotDirectory(dirs[i]); err != nil {
			return err
		}
	}
	return nil
}

func syncSnapshotDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("sync snapshot directory %q: %w", path, err)
	}
	return nil
}
