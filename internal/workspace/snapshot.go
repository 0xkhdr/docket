package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const recoveryLimit = 100

type IntegrityReport struct {
	// Workspace-relative paths. A .stage file can contain an incomplete save.
	Recoverable   []string `json:"recoverable"`
	RecoveryCount int      `json:"recovery_count"`
}

// Verify checks SQLite and all committed bodies, then reports unreferenced
// files without modifying them. It also returns recoverable paths if an
// individual committed body fails verification.
func (s *Store) Verify(ctx context.Context) (report IntegrityReport, err error) {
	report.Recoverable = []string{}
	err = s.write(ctx, func(c *sql.Conn) error {
		known := make(map[string]bool)
		revisions, err := inventory(ctx, c)
		if err != nil {
			return err
		}
		var damaged error
		for _, r := range revisions {
			if err := ctx.Err(); err != nil {
				return err
			}
			known[r.file] = true
			if _, err := r.read(s.root); err != nil && damaged == nil {
				damaged = err
			}
		}
		err = fs.WalkDir(s.root.FS(), "documents", func(file string, d fs.DirEntry, err error) error {
			if file == "documents" && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.Type().IsRegular() && !known[file] && (path.Base(file) == "body.md" || path.Base(file) == "body.stage") {
				report.RecoveryCount++
				if len(report.Recoverable) < recoveryLimit {
					report.Recoverable = append(report.Recoverable, file)
				}
			}
			return nil
		})
		return errors.Join(damaged, err)
	})
	return report, err
}

func inventory(ctx context.Context, q queryer) ([]revision, error) {
	var result string
	if err := q.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return nil, err
	}
	if result != "ok" {
		return nil, fmt.Errorf("%w: SQLite: %s", ErrIntegrity, result)
	}
	var invalid bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)
		OR EXISTS(SELECT 1 FROM records r WHERE NOT EXISTS
			(SELECT 1 FROM audit a WHERE a.owner_id=r.id AND a.action='create'))
		OR EXISTS(SELECT 1 FROM revisions r WHERE NOT EXISTS
			(SELECT 1 FROM audit a WHERE (a.owner_id,a.kind,a.revision)=(r.owner_id,r.kind,r.revision)))
		OR EXISTS(SELECT 1 FROM revisions GROUP BY owner_id,kind HAVING max(revision) != count(*))`).Scan(&invalid)
	if err != nil {
		return nil, err
	}
	if invalid {
		return nil, fmt.Errorf("%w: foreign keys, audit or revision sequence invalid", ErrIntegrity)
	}
	rows, err := q.QueryContext(ctx, "SELECT owner_id,kind,revision,path,digest FROM revisions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []revision
	for rows.Next() {
		var r revision
		if err := rows.Scan(&r.owner, &r.kind, &r.number, &r.file, &r.digest); err != nil {
			return nil, err
		}
		all = append(all, r)
	}
	return all, rows.Err()
}

const manifestName = "snapshot.json"
const manifest = "{\"format\":\"docket-workspace-snapshot\",\"version\":1}\n"
const copyMarker = ".workspace-copy-in-progress"

func refuseSnapshot(root *os.Root) error {
	for _, name := range []string{manifestName, copyMarker} {
		if _, err := root.Lstat(name); err == nil {
			return fmt.Errorf("%w: snapshot or unfinished copy: %s", ErrFormat, name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func checkBundle(root *os.Root) error {
	for _, name := range []string{copyMarker, databaseName + "-wal", databaseName + "-shm", databaseName + "-journal"} {
		if _, err := root.Lstat(name); err == nil {
			return fmt.Errorf("%w: unexpected snapshot file: %s", ErrFormat, name)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	st, err := root.Lstat(manifestName)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(len(manifest)) {
		return fmt.Errorf("%w: expected completed v1 snapshot manifest", ErrFormat)
	}
	f, err := root.Open(manifestName)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(len(manifest)+1)))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if string(b) != manifest {
		return fmt.Errorf("%w: expected completed v1 snapshot manifest", ErrFormat)
	}
	return nil
}

// Backup creates a portable directory bundle at a new path. It includes all
// committed metadata, audit and Markdown history, but excludes recovery files.
// An interrupted/failed backup may leave a partial directory without a manifest.
func (s *Store) Backup(ctx context.Context, destination string) error {
	return s.write(ctx, func(c *sql.Conn) error {
		revisions, err := inventory(ctx, c)
		if err != nil {
			return err
		}
		out, err := newDestination(s.path, destination)
		if err != nil {
			return err
		}
		defer out.Close()
		if err := copyRevisions(ctx, s.root, out, revisions); err != nil {
			return err
		}
		// VACUUM INTO takes a consistent snapshot on a separate connection.
		// The reserved writer locks the snapshot and file inventory to one state.
		f, err := out.OpenFile(databaseName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		if err := s.copyDatabase(ctx, out, info); err != nil {
			return err
		}
		f, err = out.OpenFile(databaseName, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
		if err := syncParents(out, "."); err != nil {
			return err
		}
		if err := writeImmutable(out, manifestName, manifest); err != nil {
			return err
		}
		return finishCopy(out)
	})
}

func (s *Store) copyDatabase(ctx context.Context, out *os.Root, info os.FileInfo) error {
	guard := func() error {
		if err := s.checkIdentity(); err != nil {
			return err
		}
		if err := checkRoot(out, out.Name()); err != nil {
			return err
		}
		return checkFile(out, databaseName, info)
	}
	// Use a guarded, read-only source (VACUUM INTO writes only its output).
	// This independently checks both roots even if the reservation connection
	// was opened before the directory moved.
	db, err := openGuardedDB(filepath.Join(s.path, databaseName), "ro", guard)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", filepath.Join(out.Name(), databaseName))
	return errors.Join(classify(err), guard(), db.Close())
}

// Restore verifies a completed bundle and copies it into a fresh workspace.
// Do not edit the bundle during restore or open the destination until success.
// A failed restore can leave a partial directory; retry at a different path.
func Restore(ctx context.Context, bundle, destination string) error {
	source, err := filepath.EvalSymlinks(bundle)
	if err != nil {
		return err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	in, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := checkBundle(in); err != nil {
		return err
	}
	st, err := in.Lstat(databaseName)
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%w: invalid snapshot database: %v", ErrIntegrity, err)
	}
	guard := func() error {
		if err := checkRoot(in, source); err != nil {
			return err
		}
		return checkFile(in, databaseName, st)
	}
	db, err := openGuardedDB(filepath.Join(source, databaseName), "immutable", guard)
	if err != nil {
		return err
	}
	defer db.Close()
	app, version, err := format(ctx, db)
	if err != nil {
		return err
	}
	if app != applicationID || (version != 1 && version != schemaVersion) {
		return ErrFormat
	}
	revisions, err := inventory(ctx, db)
	if err != nil {
		return err
	}
	out, err := newDestination(source, destination)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := copyRevisions(ctx, in, out, revisions); err != nil {
		return err
	}
	from, err := in.Open(databaseName)
	if err != nil {
		return err
	}
	defer from.Close()
	const staged = "restore.sqlite.stage"
	to, err := out.OpenFile(staged, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(to, from); err != nil {
		return errors.Join(err, to.Close())
	}
	if err := errors.Join(to.Sync(), to.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := guard(); err != nil {
		return err
	}
	if err := checkBundle(in); err != nil {
		return err
	}
	if err := checkRoot(out, out.Name()); err != nil {
		return err
	}
	if err := out.Rename(staged, databaseName); err != nil {
		return err
	}
	return finishCopy(out)
}

func finishCopy(out *os.Root) error {
	if err := checkRoot(out, out.Name()); err != nil {
		return err
	}
	// Persist the copied workspace before removing the guard on Open.
	if err := syncParents(out, "."); err != nil {
		return err
	}
	if err := out.Remove(copyMarker); err != nil {
		return err
	}
	return syncParents(out, ".")
}

func newDestination(source, dest string) (*os.Root, error) {
	if dest == "" {
		return nil, ErrInvalid
	}
	dest, err := filepath.Abs(dest)
	if err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dest))
	if err != nil {
		return nil, err
	}
	dest = filepath.Join(parent, filepath.Base(dest))
	rel, err := filepath.Rel(source, dest)
	if err != nil {
		return nil, err
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%w: destination inside source", ErrInvalid)
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		return nil, err
	}
	p, err := os.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	out, err := p.OpenRoot(filepath.Base(dest))
	if err != nil {
		return nil, err
	}
	if err := writeImmutable(out, copyMarker, "copy in progress\n"); err != nil {
		out.Close()
		return nil, err
	}
	if err := errors.Join(syncParents(out, "."), syncParents(p, ".")); err != nil {
		out.Close()
		return nil, err
	}
	return out, nil
}

func copyRevisions(ctx context.Context, in, out *os.Root, revisions []revision) error {
	for _, r := range revisions {
		if err := ctx.Err(); err != nil {
			return err
		}
		body, err := r.read(in)
		if err != nil {
			return err
		}
		dir := path.Dir(r.file)
		if err := documentDir(out, dir, true); err != nil {
			return err
		}
		if err := writeImmutable(out, r.file, body); err != nil {
			return err
		}
		if err := syncParents(out, dir); err != nil {
			return err
		}
	}
	return nil
}
