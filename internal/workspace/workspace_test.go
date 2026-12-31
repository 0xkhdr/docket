package workspace

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"
)

func require[T any](t *testing.T, value T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func mustOpen(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(t.Context(), path)
	require(t, s, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func fixture(t *testing.T) (*Store, Project, Docket) {
	t.Helper()
	s := mustOpen(t, filepath.Join(t.TempDir(), "workspace #%"))
	p, err := s.CreateProject(t.Context(), "Product")
	require(t, p, err)
	d, err := s.CreateDocket(t.Context(), p.ID, "First issue")
	return s, p, require(t, d, err)
}

func TestWorkspaceHelper(t *testing.T) {
	mode := os.Getenv("WORKSPACE_TEST_MODE")
	if mode == "" {
		return
	}
	if mode == "crash" {
		sqlite.MustRegisterScalarFunction("interrupt_save", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
			os.Exit(71) // No connection cleanup, defers, or SQLite COMMIT.
			return nil, nil
		})
	}
	s := mustOpen(t, os.Getenv("WORKSPACE_TEST_ROOT"))
	owner := os.Getenv("WORKSPACE_TEST_OWNER")
	if mode == "newer-wal" {
		_, err := s.db.Exec("PRAGMA wal_autocheckpoint=0; PRAGMA user_version=999")
		require(t, 0, err)
		os.Exit(72) // Leave the newer schema version in uncheckpointed WAL.
	}
	if mode == "crash" {
		_, err := s.db.Exec(`CREATE TRIGGER crash_save BEFORE INSERT ON audit
			WHEN NEW.action='save' BEGIN SELECT interrupt_save(); END`)
		require(t, 0, err)
		_, err = s.SaveDocument(t.Context(), owner, Spec, 1, "uncommitted\n")
		t.Fatalf("did not exit at audit: %v", err)
	}
	fmt.Println("ready")
	var gate [1]byte
	_, err := io.ReadFull(os.Stdin, gate[:])
	require(t, 0, err)
	_, err = s.SaveDocument(t.Context(), owner, Note, 0, mode)
	var conflict *ConflictError
	switch {
	case err == nil:
		fmt.Println("saved")
	case errors.As(err, &conflict) && conflict.Current == 1 && conflict.Expected == 0:
		fmt.Println("conflict")
	default:
		t.Fatal(err)
	}
}

func helper(t *testing.T, s *Store, owner, mode string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspaceHelper$")
	cmd.Env = append(os.Environ(), "WORKSPACE_TEST_MODE="+mode,
		"WORKSPACE_TEST_ROOT="+s.path, "WORKSPACE_TEST_OWNER="+owner)
	return cmd
}

func TestCompetingProcesses(t *testing.T) {
	s, _, d := fixture(t)
	type worker struct {
		cmd *exec.Cmd
		in  io.WriteCloser
		out *bufio.Reader
	}
	var workers []worker
	for _, name := range []string{"writer-a", "writer-b"} {
		cmd := helper(t, s, d.ID, name)
		in, err := cmd.StdinPipe()
		require(t, in, err)
		out, err := cmd.StdoutPipe()
		require(t, out, err)
		cmd.Stderr = os.Stderr
		require(t, 0, cmd.Start())
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		workers = append(workers, worker{cmd, in, bufio.NewReader(out)})
	}
	for _, w := range workers {
		line, err := w.out.ReadString('\n')
		if require(t, line, err) != "ready\n" {
			t.Fatalf("worker startup: %s", line)
		}
	}
	// Release both contenders against the same unchanged base while holding
	// the writer reservation. They cannot publish until the reservation ends.
	err := s.write(t.Context(), func(*sql.Conn) error {
		for _, w := range workers {
			if _, err := w.in.Write([]byte{1}); err != nil {
				return err
			}
			if err := w.in.Close(); err != nil {
				return err
			}
		}
		return nil
	})
	require(t, 0, err)
	results := map[string]int{}
	for _, w := range workers {
		b, err := io.ReadAll(w.out)
		require(t, b, err)
		require(t, 0, w.cmd.Wait())
		results[strings.SplitN(string(b), "\n", 2)[0]]++
	}
	if results["saved"] != 1 || results["conflict"] != 1 {
		t.Fatalf("competing results: %v", results)
	}
	var count int
	err = s.db.QueryRow("SELECT count(*) FROM audit WHERE action='save'").Scan(&count)
	if require(t, count, err) != 1 {
		t.Fatalf("save audit count = %d", count)
	}
	report, err := s.Verify(t.Context())
	if require(t, report, err).RecoveryCount != 0 {
		t.Fatalf("stale writer published files: %+v", report)
	}
}

func TestCrashRecoveryAndFreshRestore(t *testing.T) {
	s, p, d := fixture(t)
	ctx := t.Context()
	doc, err := s.SaveDocument(ctx, d.ID, Spec, 0, "# original\r\n")
	require(t, doc, err)
	_, err = s.SaveDocument(ctx, p.ID, Note, 0, "project note")
	require(t, 0, err)
	cmd := helper(t, s, d.ID, "crash")
	b, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 71 {
		t.Fatalf("crash subprocess: %v: %s", err, b)
	}
	s = mustOpen(t, s.path)
	current, err := s.ReadDocument(ctx, d.ID, Spec)
	if require(t, current, err) != doc {
		t.Fatalf("crash changed current: %+v", current)
	}
	_, err = s.db.Exec("DROP TRIGGER crash_save")
	require(t, 0, err)

	// Pin a read snapshot older than the next revision and keep it open
	// through Backup. The latest revision must come from the live WAL state.
	tx, err := s.db.BeginTx(ctx, nil)
	require(t, tx, err)
	defer tx.Rollback()
	var count int
	err = tx.QueryRow("SELECT count(*) FROM audit").Scan(&count)
	if require(t, count, err) != 4 {
		t.Fatalf("pre-retry audit count = %d", count)
	}
	next, err := s.SaveDocument(ctx, d.ID, Spec, 1, "replacement")
	require(t, next, err)
	report, err := s.Verify(ctx)
	if require(t, report, err).RecoveryCount != 1 {
		t.Fatalf("recovery: %+v", report)
	}
	orphan := report.Recoverable[0]
	b, err = s.root.ReadFile(orphan)
	if string(require(t, b, err)) != "uncommitted\n" {
		t.Fatalf("crash bytes changed: %q", b)
	}
	base := t.TempDir()
	bundle, dest := filepath.Join(base, "snapshot #%"), filepath.Join(base, "restored")
	require(t, 0, s.Backup(ctx, bundle))
	require(t, 0, Restore(ctx, bundle, dest))
	if err = Restore(ctx, bundle, dest); !errors.Is(err, os.ErrExist) {
		t.Fatalf("restore overwrote destination: %v", err)
	}
	restored := mustOpen(t, dest)
	gotProject, err := restored.ReadProject(ctx, p.ID)
	if require(t, gotProject, err) != p {
		t.Fatal(gotProject)
	}
	gotDocket, err := restored.ReadDocket(ctx, d.ID)
	if require(t, gotDocket, err) != d {
		t.Fatal(gotDocket)
	}
	for _, want := range []Document{doc, next} {
		got, err := restored.ReadRevision(ctx, d.ID, Spec, want.Revision)
		if require(t, got, err) != want {
			t.Fatalf("restored history = %+v, want %+v", got, want)
		}
	}
	err = restored.db.QueryRow("SELECT count(*) FROM audit").Scan(&count)
	if require(t, count, err) != 5 {
		t.Fatalf("restored audit count = %d", count)
	}
	report, err = restored.Verify(ctx)
	if require(t, report, err).RecoveryCount != 0 {
		t.Fatalf("restored workspace includes orphans: %+v", report)
	}
}

func TestIntegrityAndBoundedWriterWait(t *testing.T) {
	s, _, d := fixture(t)
	ctx := t.Context()
	rival := mustOpen(t, s.path)
	require(t, 0, s.write(ctx, func(*sql.Conn) error {
		start := time.Now()
		_, err := rival.SaveDocument(ctx, d.ID, Note, 0, "blocked")
		if !errors.Is(err, ErrBusy) || time.Since(start) > 3*time.Second {
			t.Fatalf("bounded wait: %v after %s", err, time.Since(start))
		}
		return nil
	}))
	for n := range 2 {
		_, err := rival.SaveDocument(ctx, d.ID, Note, n, "healthy")
		require(t, 0, err)
	}
	old, err := lookup(ctx, s.db, d.ID, Note, 1)
	require(t, old, err)
	require(t, 0, s.root.Remove(old.file))
	require(t, 0, s.root.WriteFile(old.file, []byte("tampered"), 0600))
	if _, err := s.ReadRevision(ctx, d.ID, Note, 1); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("read corrupted body: %v", err)
	}
	if _, err := s.Verify(ctx); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("verify corrupted history: %v", err)
	}
	if err := s.Backup(ctx, filepath.Join(t.TempDir(), "bad")); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("backup corrupted history: %v", err)
	}
	if _, err := s.db.Exec("INSERT INTO records(id,type,name,project_id) VALUES('bad','docket','bad','missing')"); err == nil {
		t.Fatal("foreign keys not enforced")
	}
}

func TestFailedAuditAndStagedRecovery(t *testing.T) {
	s, _, d := fixture(t)
	ctx := t.Context()
	_, err := s.db.Exec(`CREATE TRIGGER reject_save BEFORE INSERT ON audit
		WHEN NEW.action='save' BEGIN SELECT RAISE(ABORT,'rejected save'); END`)
	require(t, 0, err)
	if _, err := s.SaveDocument(ctx, d.ID, Note, 0, "published"); err == nil || !strings.Contains(err.Error(), "rejected save") {
		t.Fatalf("unexpected audit result: %v", err)
	}
	if _, err := s.ReadDocument(ctx, d.ID, Note); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed audit committed metadata: %v", err)
	}
	r := revision{owner: d.ID, kind: Note, number: 1}
	dir := r.base() + newID()
	require(t, 0, documentDir(s.root, dir, true))
	require(t, 0, writeImmutable(s.root, dir+"/body.stage", "partial"))
	_, err = s.db.Exec("DROP TRIGGER reject_save")
	require(t, 0, err)
	_, err = s.SaveDocument(ctx, d.ID, Note, 0, "retry")
	require(t, 0, err)
	report, err := s.Verify(ctx)
	if require(t, report, err).RecoveryCount != 2 {
		t.Fatalf("recovery did not find both attempts: %+v", report)
	}
	bodies := map[string]bool{}
	for _, file := range report.Recoverable {
		b, err := s.root.ReadFile(file)
		bodies[string(require(t, b, err))] = true
	}
	if !bodies["published"] || !bodies["partial"] {
		t.Fatalf("retry changed recovery bytes: %v", bodies)
	}
}

func TestOpenRejectsUnknownOrNewerSchema(t *testing.T) {
	for _, ddl := range []string{"CREATE TABLE foreign_data(x)", "PRAGMA application_id=0x444F434B; PRAGMA user_version=999"} {
		root := t.TempDir()
		file := filepath.Join(root, databaseName)
		f, err := os.Create(file)
		require(t, f, err)
		require(t, 0, f.Close())
		db, err := openGuardedDB(file, "rw", nil)
		require(t, db, err)
		_, err = db.Exec(ddl)
		require(t, 0, err)
		require(t, 0, db.Close())
		before, err := os.ReadFile(file)
		require(t, before, err)
		if s, err := Open(t.Context(), root); !errors.Is(err, ErrFormat) {
			if s != nil {
				s.Close()
			}
			t.Fatalf("unexpected format error for %q: %v", ddl, err)
		}
		after, err := os.ReadFile(file)
		if string(before) != string(require(t, after, err)) {
			t.Fatalf("foreign database changed: %s", ddl)
		}
	}
}

func TestNewerSchemaInWALIsRejectedWithoutCheckpoint(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	s, err := Open(t.Context(), root)
	require(t, s, err)
	require(t, 0, s.Close())
	b, err := helper(t, s, "", "newer-wal").CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 72 {
		t.Fatalf("foreign writer: %v: %s", err, b)
	}
	before := make(map[string]string)
	for _, name := range []string{databaseName, databaseName+"-wal"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		before[name] = string(require(t, b, err))
	}
	if opened, err := Open(t.Context(), root); !errors.Is(err, ErrFormat) {
		if opened != nil {
			opened.Close()
		}
		t.Fatalf("open accepted or failed to read newer WAL schema: %v", err)
	}
	for name, want := range before {
		b, err := os.ReadFile(filepath.Join(root, name))
		if string(require(t, b, err)) != want {
			t.Fatalf("rejected open changed %s", name)
		}
	}
}

func TestMovedWorkspaceFailsClosed(t *testing.T) {
	s, p, d := fixture(t)
	ctx := t.Context()
	_, err := s.SaveDocument(ctx, d.ID, Note, 0, "original")
	require(t, 0, err)
	moved := filepath.Join(filepath.Dir(s.path), "moved")
	replacement := filepath.Join(filepath.Dir(s.path), "replacement")
	other, err := Open(ctx, replacement)
	require(t, other, err)
	require(t, 0, other.Close())
	err = s.write(ctx, func(c *sql.Conn) error {
		if _, err := c.ExecContext(ctx, "UPDATE records SET name='must roll back' WHERE id=?", p.ID); err != nil {
			return err
		}
		if err := os.Rename(s.path, moved); err != nil {
			return err
		}
		return os.Rename(replacement, s.path)
	})
	if !errors.Is(err, ErrIntegrity) {
		t.Fatalf("commit accepted moved workspace: %v", err)
	}
	// A second physical connection must not connect to the replacement.
	s.db.SetMaxIdleConns(0)
	if conn, err := s.db.Conn(ctx); !errors.Is(err, ErrIntegrity) {
		if conn != nil {
			conn.Close()
		}
		t.Fatalf("pooled connector accepted moved workspace: %v", err)
	}
	if _, err := s.ReadDocument(ctx, d.ID, Note); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("read accepted moved workspace: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "must-not-exist")
	if err := s.Backup(ctx, dest); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("backup accepted moved workspace: %v", err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed backup created destination: %v", err)
	}
	old := mustOpen(t, moved)
	got, err := old.ReadProject(ctx, p.ID)
	if require(t, got, err) != p {
		t.Fatalf("move during write committed untrusted metadata: %+v", got)
	}
}

func TestBundleAndIncompleteRestoreCannotOpen(t *testing.T) {
	ctx := t.Context()
	s, _, d := fixture(t)
	_, err := s.SaveDocument(ctx, d.ID, Note, 0, "protected")
	require(t, 0, err)
	base := t.TempDir()
	bundle := filepath.Join(base, "bundle")
	require(t, 0, s.Backup(ctx, bundle))
	assertCannotOpen := func(path string) {
		t.Helper()
		if opened, err := Open(ctx, path); !errors.Is(err, ErrFormat) {
			if opened != nil {
				opened.Close()
			}
			t.Fatalf("Open(%q) did not reject copy: %v", path, err)
		}
	}
	assertCannotOpen(bundle)
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := filepath.Join(bundle, databaseName+suffix)
		require(t, 0, os.WriteFile(sidecar, []byte("not part of a bundle"), 0600))
		if err := Restore(ctx, bundle, filepath.Join(base, "unexpected")); !errors.Is(err, ErrFormat) {
			t.Fatalf("restore did not reject %s: %v", suffix, err)
		}
		require(t, 0, os.Remove(sidecar))
	}
	r, err := lookup(ctx, s.db, d.ID, Note, 1)
	require(t, r, err)
	require(t, 0, os.Remove(filepath.Join(bundle, filepath.FromSlash(r.file))))
	incomplete := filepath.Join(base, "incomplete")
	if err := Restore(ctx, bundle, incomplete); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("restore accepted missing committed bytes: %v", err)
	}
	assertCannotOpen(incomplete)
	mf := filepath.Join(bundle, manifestName)
	require(t, 0, os.Remove(mf))
	require(t, 0, os.WriteFile(mf, []byte(manifest+strings.Repeat(" ", 1<<20)), 0600))
	if err := Restore(ctx, bundle, filepath.Join(base, "bad-manifest")); !errors.Is(err, ErrFormat) {
		t.Fatalf("restore accepted oversized manifest: %v", err)
	}
}

func TestLinkedSQLiteIncludesWALResetFix(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "outer", "middle", "workspace"))
	var version string
	require(t, 0, s.db.QueryRow("SELECT sqlite_version()").Scan(&version))
	var major, minor, patch int
	if n, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err != nil || n != 3 ||
		major < 3 || (major == 3 && (minor < 51 || (minor == 51 && patch < 3))) {
		t.Fatalf("linked SQLite %q is below the 3.51.3 WAL-reset fix", version)
	}
	t.Logf("linked SQLite: %s", version)
}
