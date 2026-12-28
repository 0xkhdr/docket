package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"modernc.org/sqlite"
)

func TestOpenReadOnlyMissingWorkspace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	if s, err := OpenReadOnly(t.Context(), root); err == nil {
		s.Close()
		t.Fatal("opened a missing workspace")
	} else if !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only open created a workspace or could not check it: %v", err)
	}
}

func TestNewWorkspaceDatabaseIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are not supported")
	}
	root := t.TempDir()
	s, err := Open(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	info, err := os.Stat(filepath.Join(root, databaseName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("new database has group or world permissions: %v", info.Mode())
	}
}

func TestOpenRejectsDatabaseSymlink(t *testing.T) {
	target := t.TempDir()
	s, err := Open(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(target, databaseName), filepath.Join(root, databaseName)); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create test symlink: %v", err)
		}
		t.Fatal(err)
	}
	for _, open := range []func(context.Context, string) (*Store, error){OpenReadOnly, Open} {
		if s, err := open(t.Context(), root); err == nil {
			s.Close()
			t.Fatal("followed a database symlink")
		} else if !strings.Contains(err.Error(), "not a regular file") {
			t.Fatal(err)
		}
	}
}

func TestOpenReadOnlyWhileWriterReserved(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	s, err := Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.AddProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, p.ID, "Saved")
	if err != nil {
		t.Fatal(err)
	}
	writer, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	if _, err := writer.ExecContext(ctx, "UPDATE dockets SET title = 'Uncommitted'"); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if got, err := reader.Show(ctx, d.ID); err != nil || got != d {
		t.Fatalf("read while writer active: got %+v, %v; want %+v", got, err, d)
	}
	if err := writer.Rollback(); err != nil {
		t.Fatal(err)
	}
	_, err = reader.Create(ctx, p.ID, "Must not save")
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != 8 { // SQLITE_READONLY
		t.Fatalf("write from read-only store: %v", err)
	}
}

func TestOpenReadOnlyDoesNotMigrate(t *testing.T) {
	for _, identity := range []int{0, applicationID} {
		t.Run(fmt.Sprintf("%x", identity), func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, databaseName)
			before := databaseFixture(t, path, fmt.Sprintf("%s PRAGMA user_version = 1; PRAGMA application_id = %d;", legacySchema, identity))
			if s, err := OpenReadOnly(t.Context(), root); err == nil {
				s.Close()
				t.Fatal("read-only open accepted an old workspace")
			} else if !strings.Contains(err.Error(), "requires migration") {
				t.Fatalf("missing migration guidance: %v", err)
			}
			assertDatabaseUnchanged(t, path, before)
			s, err := Open(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = OpenReadOnly(t.Context(), root)
			if err != nil {
				t.Fatal(err)
			}
			s.Close()
		})
	}
}

func TestOpenLeavesForeignDatabaseUntouched(t *testing.T) {
	for _, tc := range []struct{ name, ddl string }{
		{"different application ID", legacySchema + "PRAGMA user_version = 1; PRAGMA application_id = 42;"},
		{"legacy lookalike", `CREATE TABLE projects(id, path);
CREATE TABLE dockets(id, project_id, title);
CREATE TABLE activity(sequence, action, target, occurred_at);
PRAGMA user_version = 1;`},
		{"empty SQLite database", "VACUUM"},
		{"future Docket version", fmt.Sprintf("PRAGMA application_id = %d; PRAGMA user_version = 99;", applicationID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, databaseName)
			before := databaseFixture(t, path, tc.ddl)
			for _, open := range []func(context.Context, string) (*Store, error){OpenReadOnly, Open} {
				if s, err := open(t.Context(), root); err == nil {
					s.Close()
					t.Fatal("accepted a foreign or unsupported database")
				}
				assertDatabaseUnchanged(t, path, before)
			}
		})
	}
}

func databaseFixture(t *testing.T, path, ddl string) []byte {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, execErr := db.ExecContext(t.Context(), ddl)
	closeErr := db.Close()
	if err := errors.Join(execErr, closeErr); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertDatabaseUnchanged(t *testing.T, path string, before []byte) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("database changed: %v", err)
	}
}

func TestBusyCommitRollsBackAndStoreRemainsUsable(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	s, err := Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.db.SetMaxOpenConns(1)
	// Change the timeout on the sole writer connection so COMMIT fails
	// immediately while the separate reader holds a shared lock.
	if _, err := s.db.ExecContext(ctx, "PRAGMA busy_timeout = 0"); err != nil {
		t.Fatal(err)
	}
	p, err := s.AddProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	tx, err := reader.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM dockets").Scan(&count); err != nil {
		t.Fatal(err)
	}
	failed, err := s.Create(ctx, p.ID, "Busy commit")
	var sqliteErr *sqlite.Error
	if failed.ID == "" || !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != 5 { // SQLITE_BUSY
		t.Fatalf("expected SQLITE_BUSY after inserting a docket: %+v, %v", failed, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Show(ctx, failed.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed write visible after rollback: %v", err)
	}
	if _, err := s.Create(ctx, p.ID, "Retry"); err != nil {
		t.Fatalf("store unusable after failed commit: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM activity").Scan(&count); err != nil || count != 2 {
		t.Fatalf("activity count = %d, %v; want two committed writes", count, err)
	}
}
