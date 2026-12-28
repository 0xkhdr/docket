// Package workspace implements the local Docket workflow independently of its transports.
package workspace

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var (
	ErrInvalid  = errors.New("invalid input")
	ErrNotFound = errors.New("not found")
)

type Project struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type Docket struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
}

type Store struct {
	db   *sql.DB
	root string
}

func Open(ctx context.Context, root string) (*Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(root, "docket.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	for _, pragma := range []string{"busy_timeout(3000)", "foreign_keys(1)", "synchronous(FULL)"} {
		q.Add("_pragma", pragma)
	}
	// Reserve the writer before migrations and cross-store document writes.
	q.Set("_txlock", "immediate")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, root: root}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize workspace: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	const applicationID = 0x444f434b // DOCK
	var identity int
	if err := tx.QueryRowContext(ctx, "PRAGMA application_id").Scan(&identity); err != nil {
		return err
	}
	if identity != 0 && identity != applicationID {
		return errors.New("database belongs to a different application")
	}
	if identity == 0 {
		var objects, matches int
		if err := tx.QueryRowContext(ctx, `SELECT count(*),
count(*) FILTER (WHERE type = 'table' AND name IN ('projects', 'dockets', 'activity'))
FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%'`).Scan(&objects, &matches); err != nil {
			return err
		}
		if !(version == 0 && objects == 0 || version == 1 && objects == 3 && matches == 3) {
			return errors.New("database is not a recognized Docket workspace")
		}
		if version == 1 {
			for _, query := range []string{
				"SELECT id,path FROM projects LIMIT 0",
				"SELECT id,project_id,title FROM dockets LIMIT 0",
				"SELECT sequence,action,target,occurred_at FROM activity LIMIT 0",
			} {
				rows, err := tx.QueryContext(ctx, query)
				if err != nil {
					return fmt.Errorf("invalid legacy Docket workspace: %w", err)
				}
				if err := rows.Close(); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
			return err
		}
	}
	if version == 0 {
		if _, err := tx.ExecContext(ctx, `
CREATE TABLE projects (id TEXT PRIMARY KEY NOT NULL, path TEXT NOT NULL UNIQUE) STRICT;
CREATE TABLE dockets (
    id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects(id),
    title TEXT NOT NULL
) STRICT;
CREATE TABLE activity (
    sequence INTEGER PRIMARY KEY,
    action TEXT NOT NULL,
    target TEXT NOT NULL,
    occurred_at TEXT NOT NULL
) STRICT;
PRAGMA user_version = 1;`); err != nil {
			return err
		}
		version = 1
	}
	switch version {
	case 1:
		if _, err := tx.ExecContext(ctx, `
CREATE TABLE document_revisions (
    docket_id TEXT NOT NULL REFERENCES dockets(id),
    kind TEXT NOT NULL CHECK (kind IN ('note', 'spec')),
    revision INTEGER NOT NULL CHECK (revision > 0),
    path TEXT NOT NULL UNIQUE,
    sha256 BLOB NOT NULL CHECK (length(sha256) = 32),
    PRIMARY KEY (docket_id, kind, revision)
) STRICT;
CREATE TABLE documents (
    docket_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    revision INTEGER NOT NULL,
    PRIMARY KEY (docket_id, kind),
    FOREIGN KEY (docket_id, kind, revision) REFERENCES document_revisions(docket_id, kind, revision)
) STRICT;
PRAGMA user_version = 2;`); err != nil {
			return err
		}
	case 2:
	default:
		return fmt.Errorf("unsupported schema version %d", version)
	}
	return tx.Commit()
}

func (s *Store) AddProject(ctx context.Context, path string) (Project, error) {
	if path == "" {
		return Project{}, fmt.Errorf("%w: project path is required", ErrInvalid)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return Project{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Project{}, fmt.Errorf("%w: project directory: %v", ErrInvalid, err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return Project{}, fmt.Errorf("%w: project path must be a directory", ErrInvalid)
	}
	var p Project
	err = s.write(ctx, "project.add", &p.ID, func(tx *sql.Tx) (bool, error) {
		p.Path = path
		err := tx.QueryRowContext(ctx, `INSERT INTO projects VALUES (lower(hex(randomblob(16))), ?)
ON CONFLICT(path) DO NOTHING RETURNING id`, path).Scan(&p.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, tx.QueryRowContext(ctx, `SELECT id FROM projects WHERE path = ?`, path).Scan(&p.ID)
		}
		return true, err
	})
	return p, err
}

func (s *Store) Create(ctx context.Context, projectID, title string) (Docket, error) {
	title = strings.TrimSpace(title)
	if projectID == "" || title == "" || len(title) > 512 || !utf8.ValidString(title) {
		return Docket{}, fmt.Errorf("%w: project ID and a UTF-8 title up to 512 bytes are required", ErrInvalid)
	}
	d := Docket{ProjectID: projectID, Title: title}
	err := s.write(ctx, "docket.create", &d.ID, func(tx *sql.Tx) (bool, error) {
		err := tx.QueryRowContext(ctx, `INSERT INTO dockets
SELECT lower(hex(randomblob(16))), id, ? FROM projects WHERE id = ? RETURNING id`, title, projectID).Scan(&d.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("%w: project %q", ErrNotFound, projectID)
		}
		return true, err
	})
	return d, err
}

func (s *Store) Show(ctx context.Context, id string) (Docket, error) {
	var d Docket
	err := s.db.QueryRowContext(ctx, `SELECT id, project_id, title FROM dockets WHERE id = ?`, id).
		Scan(&d.ID, &d.ProjectID, &d.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return Docket{}, fmt.Errorf("%w: docket %q", ErrNotFound, id)
	}
	return d, err
}

func (s *Store) write(ctx context.Context, action string, target *string, mutate func(*sql.Tx) (bool, error)) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	changed, err := mutate(tx)
	if err != nil {
		return err
	}
	if changed {
		if _, err := tx.ExecContext(ctx, `INSERT INTO activity(action,target,occurred_at) VALUES (?,?,?)`,
			action, *target, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		// A failed SQLite COMMIT can leave the transaction open. database/sql
		// considers the Tx done, so discard the underlying connection.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		return err
	}
	return nil
}
