// Package workspace owns Docket's local metadata and immutable Markdown history.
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

	"modernc.org/sqlite"
)

var (
	ErrNotFound  = errors.New("workspace record not found")
	ErrInvalid   = errors.New("invalid workspace input")
	ErrConflict  = errors.New("stale document revision")
	ErrIntegrity = errors.New("workspace integrity failure")
	ErrFormat    = errors.New("unsupported workspace format")
	ErrBusy      = errors.New("workspace busy")
)

const (
	databaseName  = "docket.sqlite"
	applicationID = 0x444F434B // DOCK
	schemaVersion = 6
)

type Store struct {
	db     *sql.DB
	root   *os.Root
	path   string
	dbInfo os.FileInfo
}

// Open initializes or opens a workspace at an explicit local filesystem path.
// Existing directory permissions are not changed.
func Open(ctx context.Context, path string) (*Store, error) {
	return open(ctx, path, true)
}

// OpenExisting opens and, if needed, migrates a workspace without creating a
// missing directory or database.
func OpenExisting(ctx context.Context, path string) (*Store, error) {
	return open(ctx, path, false)
}

func open(ctx context.Context, path string, create bool) (_ *Store, err error) {
	if path == "" {
		return nil, ErrInvalid
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if create {
		if err := mkdirDurable(path); err != nil {
			return nil, err
		}
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	s := &Store{root: root, path: path}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	if err := refuseSnapshot(root); err != nil {
		return nil, err
	}
	if create {
		f, err := root.OpenFile(databaseName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err == nil {
			if err = f.Close(); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	for _, name := range []string{databaseName, databaseName + "-wal", databaseName + "-shm", databaseName + "-journal"} {
		st, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) && name != databaseName {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: not a regular file: %s", ErrIntegrity, name)
		}
	}
	s.dbInfo, err = root.Lstat(databaseName)
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(path, databaseName)
	// Never open an unsupported database writable: closing even an idle
	// writable connection can checkpoint and remove the caller's WAL.
	preflight, err := openGuardedDB(dbPath, "ro", s.checkIdentity)
	if err != nil {
		return nil, err
	}
	app, version, err := format(ctx, preflight)
	if err == nil && app == 0 && version == 0 {
		err = checkEmpty(ctx, preflight)
	} else if err == nil && (app != applicationID || version < 1 || version > schemaVersion) {
		err = fmt.Errorf("%w: application %x, schema %d", ErrFormat, app, version)
	}
	if err := errors.Join(err, preflight.Close()); err != nil {
		return nil, classify(err)
	}
	if s.db, err = openGuardedDB(dbPath, "rw", s.checkIdentity); err != nil {
		return nil, err
	}
	// Existing workspaces can open while another process is saving in WAL.
	// Inspect again under a reservation only when initialization is possible.
	if (app == 0 && version == 0) || (app == applicationID && version >= 1 && version < schemaVersion) {
		err = s.write(ctx, func(c *sql.Conn) error {
			app, version, err := format(ctx, c)
			if err != nil {
				return err
			}
			switch {
			case app == applicationID && version == schemaVersion:
				return nil
			case app == applicationID && version >= 1 && version < schemaVersion:
				return migrate(ctx, c, version)
			case app != 0 || version != 0:
				return fmt.Errorf("%w: application %x, schema %d", ErrFormat, app, version)
			case !create:
				return fmt.Errorf("%w: uninitialized database", ErrFormat)
			}
			if err := checkEmpty(ctx, c); err != nil {
				return err
			}
			if _, err = c.ExecContext(ctx, schemaV1); err != nil {
				return err
			}
			return migrate(ctx, c, 1)
		})
		if err != nil {
			return nil, err
		}
	}
	if err := s.checkIdentity(); err != nil {
		return nil, err
	}
	var mode string
	if err = s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return nil, classify(err)
	}
	if mode != "wal" {
		if err = s.db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
			return nil, classify(err)
		}
	}
	if mode != "wal" {
		return nil, fmt.Errorf("SQLite did not enable WAL: %s", mode)
	}
	if err := s.checkIdentity(); err != nil {
		return nil, err
	}
	return s, nil
}

func openGuardedDB(path, mode string, guard func() error) (*sql.DB, error) {
	q := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(750)", "foreign_keys(ON)", "synchronous(FULL)"}}
	if mode == "immutable" {
		q.Set("mode", "ro")
		q.Set("immutable", "1")
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil || guard == nil {
		return db, err
	}
	d := db.Driver()
	_ = db.Close() // No physical connections have been opened.
	return sql.OpenDB(guardedConnector{d, u.String(), guard}), nil
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func format(ctx context.Context, q queryer) (app, version int, err error) {
	err = q.QueryRowContext(ctx, "SELECT application_id,user_version FROM pragma_application_id, pragma_user_version").Scan(&app, &version)
	return
}

func checkEmpty(ctx context.Context, q queryer) error {
	var objects int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&objects); err != nil {
		return err
	}
	if objects != 0 {
		return fmt.Errorf("%w: unrecognized database", ErrFormat)
	}
	return nil
}

func (s *Store) Close() error {
	var err error
	if s.db != nil {
		err = s.db.Close()
	}
	return errors.Join(err, s.root.Close())
}

func classify(err error) error {
	var se *sqlite.Error
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case errors.As(err, &se) && (se.Code()&255 == 5 || se.Code()&255 == 6):
		return errors.Join(ErrBusy, err)
	default:
		return err
	}
}

// Every writer, including cross-store inspection/snapshot operations, reserves
// the same SQLite writer slot. Keep this connection pinned through cleanup.
func (s *Store) write(ctx context.Context, fn func(*sql.Conn) error) (err error) {
	defer func() { err = classify(err) }()
	if err := s.checkIdentity(); err != nil {
		return err
	}
	c, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, rollbackErr := c.ExecContext(cleanup, "ROLLBACK"); rollbackErr != nil {
				// BEGIN/COMMIT may have been interrupted after changing state.
				// Never put a potentially open transaction back in the pool.
				_ = c.Raw(func(any) error { return driver.ErrBadConn })
			}
		}
	}()
	if _, err := c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := s.checkIdentity(); err != nil {
		return err
	}
	if err := fn(c); err != nil {
		return err
	}
	if err := s.checkIdentity(); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "COMMIT")
	committed = err == nil
	if committed {
		return s.checkIdentity()
	}
	return err
}

func migrate(ctx context.Context, c *sql.Conn, version int) error {
	for _, ddl := range []string{schemaV2, schemaV3, schemaV4, schemaV5, schemaV6}[version-1:] {
		if _, err := c.ExecContext(ctx, ddl); err != nil {
			return err
		}
	}
	return nil
}

const schemaV1 = `
CREATE TABLE records (
  id TEXT PRIMARY KEY,
  type TEXT NOT NULL CHECK(type IN ('project','docket')),
  name TEXT NOT NULL,
  project_id TEXT,
  parent_type TEXT GENERATED ALWAYS AS ('project') VIRTUAL,
  UNIQUE(id,type),
  FOREIGN KEY(project_id,parent_type) REFERENCES records(id,type),
  CHECK((type='project' AND project_id IS NULL) OR (type='docket' AND project_id IS NOT NULL))
) STRICT;
` + revisionTableStart + `'note','spec'` + revisionTableEnd + auditSchema + `
PRAGMA application_id = 0x444F434B;
PRAGMA user_version = 1;
`

const revisionTableStart = `
CREATE TABLE revisions (
  owner_id TEXT NOT NULL REFERENCES records(id),
  kind TEXT NOT NULL CHECK(kind IN (`

const revisionTableEnd = `)),
  revision INTEGER NOT NULL CHECK(revision > 0),
  path TEXT NOT NULL UNIQUE,
  digest TEXT NOT NULL CHECK(length(digest)=64),
  PRIMARY KEY(owner_id,kind,revision)
) STRICT;`

const auditSchema = `
CREATE TABLE audit (
  sequence INTEGER PRIMARY KEY,
  action TEXT NOT NULL,
  owner_id TEXT NOT NULL REFERENCES records(id),
  kind TEXT,
  revision INTEGER,
  occurred_at TEXT NOT NULL,
  CHECK((action='create' AND kind IS NULL AND revision IS NULL) OR
        (action='save' AND kind IS NOT NULL AND revision IS NOT NULL)),
  FOREIGN KEY(owner_id,kind,revision) REFERENCES revisions(owner_id,kind,revision)
) STRICT;
CREATE UNIQUE INDEX audit_create ON audit(owner_id) WHERE action='create';
CREATE UNIQUE INDEX audit_save ON audit(owner_id,kind,revision) WHERE action='save';
`

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Docket struct{ ID, ProjectID, Name string }

func (s *Store) CreateProject(ctx context.Context, name string) (Project, error) {
	id, err := s.create(ctx, "project", nil, name)
	return Project{ID: id, Name: name}, err
}

func (s *Store) CreateDocket(ctx context.Context, projectID, name string) (Docket, error) {
	id, err := s.create(ctx, "docket", projectID, name)
	return Docket{ID: id, ProjectID: projectID, Name: name}, err
}

func (s *Store) create(ctx context.Context, typ string, parent any, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("%w: empty name", ErrInvalid)
	}
	id := newID()
	err := s.write(ctx, func(c *sql.Conn) error {
		if typ == "docket" {
			var exists int
			if err := c.QueryRowContext(ctx, "SELECT 1 FROM records WHERE id=? AND type='project'", parent).Scan(&exists); err != nil {
				return err
			}
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO records(id,type,name,project_id) VALUES(?,?,?,?)", id, typ, name, parent); err != nil {
			return err
		}
		return audit(ctx, c, "create", id, nil, nil)
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) ReadProject(ctx context.Context, id string) (Project, error) {
	var p Project
	if err := s.checkIdentity(); err != nil {
		return p, err
	}
	err := s.db.QueryRowContext(ctx, "SELECT id,name FROM records WHERE id=? AND type='project'", id).Scan(&p.ID, &p.Name)
	if check := s.checkIdentity(); check != nil {
		return Project{}, check
	}
	return p, classify(err)
}

func (s *Store) ReadDocket(ctx context.Context, id string) (Docket, error) {
	var d Docket
	if err := s.checkIdentity(); err != nil {
		return d, err
	}
	err := s.db.QueryRowContext(ctx, "SELECT id,project_id,name FROM records WHERE id=? AND type='docket'", id).Scan(&d.ID, &d.ProjectID, &d.Name)
	if check := s.checkIdentity(); check != nil {
		return Docket{}, check
	}
	return d, classify(err)
}

func audit(ctx context.Context, c *sql.Conn, action, id string, kind, revision any) error {
	_, err := c.ExecContext(ctx, "INSERT INTO audit(action,owner_id,kind,revision,occurred_at) VALUES(?,?,?,?,?)",
		action, id, kind, revision, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}
