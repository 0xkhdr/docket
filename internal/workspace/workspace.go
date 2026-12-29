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

const (
	databaseName  = "docket.sqlite"
	applicationID = 0x444f434b // DOCK
	schemaVersion = 9
)

type Project struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type Docket struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	Stage     string `json:"stage"`
	Archived  bool   `json:"archived"`
	Version   int    `json:"version"`
	Blocked   bool   `json:"blocked"`
	Paused    bool   `json:"paused"`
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
	path := filepath.Join(root, databaseName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	s, err := openDatabase(root, "rw")
	if err != nil {
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		s.Close()
		return nil, fmt.Errorf("initialize workspace: %w", err)
	}
	return s, nil
}

// OpenReadOnly opens an existing, current workspace without initializing or
// migrating it or reserving a writer.
func OpenReadOnly(ctx context.Context, root string) (*Store, error) {
	return openCurrent(ctx, root, "ro")
}

// OpenExisting opens a current workspace for writes without initializing or migrating it.
func OpenExisting(ctx context.Context, root string) (*Store, error) {
	return openCurrent(ctx, root, "rw")
}

func openCurrent(ctx context.Context, root, mode string) (*Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	s, err := openDatabase(root, mode)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: workspace database: %w", ErrNotFound, err)
	}
	if err != nil {
		return nil, err
	}
	if err := s.validateCurrent(ctx); err != nil {
		s.Close()
		return nil, fmt.Errorf("open existing workspace: %w", err)
	}
	return s, nil
}

func openDatabase(root, mode string) (*Store, error) {
	path := filepath.Join(root, databaseName)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("workspace database %q is not a regular file", path)
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", mode)
	q.Add("_pragma", "busy_timeout(3000)")
	if mode == "rw" {
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "synchronous(FULL)")
		// Reserve the writer before migrations and cross-store writes.
		q.Set("_txlock", "immediate")
	}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	return &Store{db: db, root: root}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) validateCurrent(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	identity, version, err := workspaceHeader(ctx, tx)
	if err != nil {
		return err
	}
	switch {
	case identity == applicationID && version == schemaVersion:
		return nil
	case identity == applicationID && version >= 1 && version < schemaVersion:
	case identity == 0 && version == 1:
		if err := validateLegacySchema(ctx, tx); err != nil {
			return err
		}
	case identity == applicationID:
		return fmt.Errorf("unsupported schema version %d (expected %d)", version, schemaVersion)
	default:
		return errors.New("database is not a recognized Docket workspace")
	}
	return fmt.Errorf("workspace schema version %d requires migration; open it with a write command (for example, docket --workspace <workspace> project add --path <project>)", version)
}

func workspaceHeader(ctx context.Context, tx *sql.Tx) (identity, version int, err error) {
	err = tx.QueryRowContext(ctx, `SELECT application_id, user_version
FROM pragma_application_id(), pragma_user_version()`).Scan(&identity, &version)
	return
}

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	identity, version, err := workspaceHeader(ctx, tx)
	if err != nil {
		return err
	}
	if identity != 0 && identity != applicationID {
		return errors.New("database belongs to a different application")
	}
	if identity == 0 {
		switch version {
		case 0:
			info, err := os.Stat(filepath.Join(s.root, databaseName))
			if err != nil {
				return err
			}
			if info.Size() != 0 {
				return errors.New("database is not a recognized Docket workspace")
			}
		case 1:
			if err := validateLegacySchema(ctx, tx); err != nil {
				return err
			}
		default:
			return errors.New("database is not a recognized Docket workspace")
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
			return err
		}
	}
	if version == 0 {
		if _, err := tx.ExecContext(ctx, legacySchema+"PRAGMA user_version = 1;"); err != nil {
			return err
		}
		version = 1
	}
	if version == 1 {
		if _, err := tx.ExecContext(ctx, documentSchema+"PRAGMA user_version = 2;"); err != nil {
			return err
		}
		version = 2
	}
	if version == 2 {
		if _, err := tx.ExecContext(ctx, decisionSchema+"PRAGMA user_version = 3;"); err != nil {
			return err
		}
		version = 3
	}
	if version == 3 {
		if _, err := tx.ExecContext(ctx, recordSchema+"PRAGMA user_version = 4;"); err != nil {
			return err
		}
		version = 4
	}
	if version == 4 {
		if _, err := tx.ExecContext(ctx, gitLinkSchema+"PRAGMA user_version = 5;"); err != nil {
			return err
		}
		version = 5
	}
	if version == 5 {
		if _, err := tx.ExecContext(ctx, jiraImportSchema+"PRAGMA user_version = 6;"); err != nil {
			return err
		}
		version = 6
	}
	if version == 6 {
		if _, err := tx.ExecContext(ctx, contributionSchema+"PRAGMA user_version = 7;"); err != nil {
			return err
		}
		version = 7
	}
	if version == 7 {
		if _, err := tx.ExecContext(ctx, evidenceSchema+"PRAGMA user_version = 8;"); err != nil {
			return err
		}
		version = 8
	}
	if version == 8 {
		if _, err := tx.ExecContext(ctx, docketLifecycleSchema+"PRAGMA user_version = 9;"); err != nil {
			return err
		}
		version = 9
	}
	if version != schemaVersion {
		return fmt.Errorf("unsupported schema version %d", version)
	}
	return tx.Commit()
}

const documentSchema = `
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
`

const decisionSchema = `
CREATE TABLE decisions (
    id TEXT PRIMARY KEY NOT NULL,
    docket_id TEXT NOT NULL REFERENCES dockets(id),
    current_revision INTEGER NOT NULL CHECK (current_revision > 0),
    accepted_revision INTEGER,
    accepted_by TEXT,
    CHECK ((accepted_revision IS NULL) = (accepted_by IS NULL)),
    CHECK (accepted_revision IS NULL OR accepted_revision = current_revision),
    FOREIGN KEY (id, current_revision) REFERENCES decision_revisions(decision_id, revision)
        DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE INDEX decisions_by_docket ON decisions(docket_id, id);
CREATE TABLE decision_revisions (
    decision_id TEXT NOT NULL REFERENCES decisions(id),
    revision INTEGER NOT NULL CHECK (revision > 0),
    text TEXT NOT NULL,
    rationale TEXT NOT NULL,
    PRIMARY KEY (decision_id, revision)
) STRICT;
CREATE TRIGGER decision_revision_no_update BEFORE UPDATE ON decision_revisions
BEGIN SELECT RAISE(ABORT, 'decision revisions are immutable'); END;
CREATE TRIGGER decision_revision_no_delete BEFORE DELETE ON decision_revisions
BEGIN SELECT RAISE(ABORT, 'decision revisions are immutable'); END;
CREATE TRIGGER accepted_decision_no_update BEFORE UPDATE ON decisions
WHEN OLD.accepted_revision IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'accepted decisions are immutable'); END;
`

const legacySchema = `CREATE TABLE projects (id TEXT PRIMARY KEY NOT NULL, path TEXT NOT NULL UNIQUE) STRICT;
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
`

// The original release had no application ID. Only adopt databases with
// the schema it shipped, not arbitrary tables with matching names and columns.
func validateLegacySchema(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT sql FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	normalize := func(ddl string) string {
		return strings.NewReplacer("( ", "(", " )", ")").Replace(strings.Join(strings.Fields(ddl), " "))
	}
	expected := make(map[string]bool)
	for _, ddl := range strings.Split(strings.TrimSpace(legacySchema), ";") {
		if ddl = normalize(ddl); ddl != "" {
			expected[ddl] = true
		}
	}
	for rows.Next() {
		var ddl string
		if err := rows.Scan(&ddl); err != nil {
			return err
		}
		ddl = normalize(ddl)
		if !expected[ddl] {
			return errors.New("database is not a recognized legacy Docket workspace")
		}
		delete(expected, ddl)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(expected) != 0 {
		return errors.New("database is not a recognized legacy Docket workspace")
	}
	return nil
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
		err := scanDocket(tx.QueryRowContext(ctx, `INSERT INTO dockets (id, project_id, title)
SELECT lower(hex(randomblob(16))), id, ? FROM projects WHERE id = ? RETURNING `+docketColumns, title, projectID), &d)
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("%w: project %q", ErrNotFound, projectID)
		}
		return true, err
	})
	return d, err
}

func (s *Store) Show(ctx context.Context, id string) (Docket, error) {
	var d Docket
	err := scanDocket(s.db.QueryRowContext(ctx, `SELECT `+docketColumns+` FROM dockets WHERE id = ?`, id), &d)
	if errors.Is(err, sql.ErrNoRows) {
		return Docket{}, fmt.Errorf("%w: docket %q", ErrNotFound, id)
	}
	return d, err
}

func (s *Store) write(ctx context.Context, action string, target *string, mutate func(*sql.Tx) (bool, error)) error {
	return s.transact(ctx, func(tx *sql.Tx) error {
		changed, err := mutate(tx)
		if err == nil && changed {
			_, err = recordActivity(ctx, tx, action, *target)
		}
		return err
	})
}

func recordActivity(ctx context.Context, tx *sql.Tx, action, target string) (int64, error) {
	var sequence int64
	err := tx.QueryRowContext(ctx, `INSERT INTO activity(action,target,occurred_at) VALUES (?,?,?)
RETURNING sequence`, action, target, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&sequence)
	return sequence, err
}

func (s *Store) transact(ctx context.Context, mutate func(*sql.Tx) error) error {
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
	if err := mutate(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		// A failed SQLite COMMIT can leave the transaction open. database/sql
		// considers the Tx done, so discard the underlying connection.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		return err
	}
	return nil
}
