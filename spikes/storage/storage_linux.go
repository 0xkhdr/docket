// Package storage is a Linux-only experiment, not a workspace format contract.
package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

type Store struct {
	root string
	db   *sql.DB
}

func Open(ctx context.Context, root string) (*Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{root, filepath.Join(root, "documents"), filepath.Join(root, "recovery")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	uri := url.URL{Scheme: "file", Path: root + "/docket.sqlite"}
	q := uri.Query()
	for _, pragma := range []string{"busy_timeout(200)", "foreign_keys(1)", "synchronous(FULL)"} {
		q.Add("_pragma", pragma)
	}
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	s := &Store{root, db}
	err = s.locked(ctx, func() error {
		if err := syncDir(root); err != nil {
			return err
		}
		var version int
		if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version > 1 {
			return fmt.Errorf("unsupported workspace schema %d", version)
		}
		var mode string
		if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
			return err
		}
		if mode != "wal" {
			return fmt.Errorf("expected WAL, got %q", mode)
		}
		if version == 1 {
			return nil
		}
		return s.transaction(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `
CREATE TABLE documents (
 id TEXT PRIMARY KEY, project TEXT NOT NULL, docket TEXT NOT NULL,
 current INTEGER NOT NULL,
 FOREIGN KEY(id, current) REFERENCES revisions(doc, version) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE revisions (
 doc TEXT NOT NULL REFERENCES documents(id), version INTEGER NOT NULL,
 path TEXT NOT NULL UNIQUE, hash TEXT NOT NULL, PRIMARY KEY(doc, version)
);
CREATE TABLE audit (
 doc TEXT NOT NULL, version INTEGER NOT NULL, PRIMARY KEY(doc, version),
 FOREIGN KEY(doc, version) REFERENCES revisions(doc, version)
);
CREATE VIRTUAL TABLE search USING fts5(doc UNINDEXED, body);
PRAGMA user_version=1;`)
			return err
		})
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) locked(ctx context.Context, fn func() error) error {
	// Never unlink the lock file: every process must lock the same inode.
	f, err := os.OpenFile(filepath.Join(s.root, ".write.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := wait.Err(); err != nil {
			return fmt.Errorf("workspace lock: %w", err)
		}
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return fn()
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			return err
		}
		select {
		case <-wait.Done():
		case <-tick.C:
		}
	}
}

func (s *Store) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type Conflict struct{ Expected, Actual int }

func (c *Conflict) Error() string {
	return fmt.Sprintf("revision conflict: expected %d, current %d", c.Expected, c.Actual)
}

type revision struct {
	Doc     string
	Version int
	Path    string
	Hash    string
}

func digest(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func writeNew(path string, body []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func (s *Store) Save(ctx context.Context, doc, project, docket string, expected int, body string) error {
	return s.save(ctx, doc, project, docket, expected, body, nil)
}

func (s *Store) save(ctx context.Context, doc, project, docket string, expected int, body string, checkpoint func(string)) error {
	if doc == "" || project == "" || docket == "" || expected < 0 ||
		strings.TrimSpace(body) == "" || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return errors.New("invalid document identifiers, base revision or Markdown")
	}
	at := func(stage string) {
		if checkpoint != nil {
			checkpoint(stage)
		}
	}
	return s.locked(ctx, func() error {
		actual := 0
		var oldProject, oldDocket string
		err := s.db.QueryRowContext(ctx, "SELECT current, project, docket FROM documents WHERE id=?", doc).
			Scan(&actual, &oldProject, &oldDocket)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if actual != expected {
			return &Conflict{expected, actual}
		}
		if actual != 0 && (project != oldProject || docket != oldDocket) {
			return errors.New("document scope cannot change in this spike")
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return err
		}
		id := hex.EncodeToString(nonce[:])
		r := revision{doc, actual + 1, fmt.Sprintf("documents/r%06d-%s.md", actual+1, id), digest([]byte(body))}
		final := filepath.Join(s.root, r.Path)
		if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("revision path not available: %s (%v)", r.Path, err)
		}
		manifest := filepath.Join(s.root, "recovery", id+".json")
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if err := writeNew(manifest+".tmp", data, 0400); err != nil {
			return err
		}
		if err := os.Rename(manifest+".tmp", manifest); err != nil {
			return err
		}
		if err := syncDir(filepath.Dir(manifest)); err != nil {
			return err
		}
		if err := writeNew(final+".tmp", []byte(body), 0400); err != nil {
			return err
		}
		if err := syncDir(filepath.Dir(final)); err != nil {
			return err
		}
		at("staged")
		if err := os.Rename(final+".tmp", final); err != nil {
			return err
		}
		if err := syncDir(filepath.Dir(final)); err != nil {
			return err
		}
		at("published")
		err = s.transaction(ctx, func(tx *sql.Tx) error {
			if actual == 0 {
				if _, err := tx.ExecContext(ctx, "INSERT INTO documents VALUES(?,?,?,?)", doc, project, docket, r.Version); err != nil {
					return err
				}
			} else {
				res, err := tx.ExecContext(ctx, "UPDATE documents SET current=? WHERE id=? AND current=?", r.Version, doc, expected)
				if err != nil {
					return err
				}
				if n, err := res.RowsAffected(); err != nil || n != 1 {
					return fmt.Errorf("pointer update did not match base: rows=%d err=%v", n, err)
				}
			}
			for _, op := range []struct {
				query string
				args  []any
			}{
				{"INSERT INTO revisions VALUES(?,?,?,?)", []any{doc, r.Version, r.Path, r.Hash}},
				{"INSERT INTO audit VALUES(?,?)", []any{doc, r.Version}},
				{"DELETE FROM search WHERE doc=?", []any{doc}},
				{"INSERT INTO search VALUES(?,?)", []any{doc, body}},
			} {
				if _, err := tx.ExecContext(ctx, op.query, op.args...); err != nil {
					return err
				}
			}
			at("uncommitted")
			return nil
		})
		if err == nil {
			at("committed")
			// Cleanup is optional: recovery distinguishes committed manifests.
			if os.Remove(manifest) == nil {
				_ = syncDir(filepath.Dir(manifest))
			}
		}
		return err
	})
}

type IntegrityError struct {
	Path string
	Err  error
}

func (e *IntegrityError) Error() string {
	return fmt.Sprintf("integrity failure: %s: %v", e.Path, e.Err)
}
func (e *IntegrityError) Unwrap() error { return e.Err }

func (s *Store) verified(path, hash string) ([]byte, error) {
	body, err := os.ReadFile(filepath.Join(s.root, path))
	if err == nil && digest(body) != hash {
		err = errors.New("SHA-256 mismatch")
	}
	if err != nil {
		return nil, &IntegrityError{path, err}
	}
	return body, nil
}

const currentRevisions = `SELECT r.doc, r.version, r.path, r.hash
FROM documents d JOIN revisions r ON r.doc=d.id AND r.version=d.current`

func (s *Store) Read(ctx context.Context, doc string) (int, string, error) {
	var r revision
	err := s.db.QueryRowContext(ctx, currentRevisions+" WHERE d.id=?", doc).
		Scan(&r.Doc, &r.Version, &r.Path, &r.Hash)
	if err != nil {
		return 0, "", err
	}
	body, err := s.verified(r.Path, r.Hash)
	return r.Version, string(body), err
}

type Finding struct {
	Kind string
	Path string
	// Detail explains integrity failures or identifies a candidate's state.
	Detail string
}

// Inspect reports, but never deletes or automatically promotes, recovery artifacts.
func (s *Store) Inspect(ctx context.Context) ([]Finding, error) {
	var findings []Finding
	err := s.locked(ctx, func() error {
		committed := make(map[string]revision)
		rows, err := s.db.QueryContext(ctx, "SELECT doc,version,path,hash FROM revisions ORDER BY path")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r revision
			if err := rows.Scan(&r.Doc, &r.Version, &r.Path, &r.Hash); err != nil {
				return err
			}
			committed[r.Path] = r
			if _, err := s.verified(r.Path, r.Hash); err != nil {
				findings = append(findings, Finding{"integrity", r.Path, err.Error()})
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		dir := filepath.Join(s.root, "recovery")
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			path := filepath.Join("recovery", name)
			id := strings.TrimSuffix(name, ".json")
			if !strings.HasSuffix(name, ".json") {
				findings = append(findings, Finding{"artifact", path, "unfinished or unknown manifest"})
				continue
			}
			var r revision
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			nonce, nonceErr := hex.DecodeString(id)
			if json.Unmarshal(data, &r) != nil || nonceErr != nil || len(nonce) != 16 ||
				r.Path != fmt.Sprintf("documents/r%06d-%s.md", r.Version, id) {
				findings = append(findings, Finding{"artifact", path, "invalid manifest"})
				continue
			}
			if committed[r.Path] == r {
				continue
			}
			candidate := r.Path
			_, err = s.verified(candidate, r.Hash)
			if errors.Is(err, os.ErrNotExist) {
				candidate += ".tmp"
				_, err = s.verified(candidate, r.Hash)
			}
			detail := "verified unsaved revision"
			if err != nil {
				detail = err.Error()
			}
			findings = append(findings, Finding{"interrupted", candidate, detail})
		}
		return nil
	})
	return findings, err
}

// Search treats input as a literal FTS token phrase, not FTS query syntax.
// Empty project or docket means no filter on that field.
func (s *Store) Search(ctx context.Context, text, project, docket string) ([]string, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	phrase := `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
	rows, err := s.db.QueryContext(ctx, `SELECT d.id FROM search
JOIN documents d ON d.id=search.doc WHERE search MATCH ?
AND (?='' OR d.project=?) AND (?='' OR d.docket=?) ORDER BY rank,d.id`,
		phrase, project, project, docket, docket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) Rebuild(ctx context.Context) error {
	return s.locked(ctx, func() error {
		return s.transaction(ctx, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, currentRevisions)
			if err != nil {
				return err
			}
			var revisions []revision
			for rows.Next() {
				var r revision
				if err := rows.Scan(&r.Doc, &r.Version, &r.Path, &r.Hash); err != nil {
					rows.Close()
					return err
				}
				revisions = append(revisions, r)
			}
			if err := errors.Join(rows.Err(), rows.Close()); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM search"); err != nil {
				return err
			}
			for _, r := range revisions {
				body, err := s.verified(r.Path, r.Hash)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO search VALUES(?,?)", r.Doc, string(body)); err != nil {
					return err
				}
			}
			return nil
		})
	})
}
