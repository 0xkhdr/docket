package storage

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	sqlite "modernc.org/sqlite"
)

var ctx = context.Background()

func openTest(t *testing.T, root string) *Store {
	t.Helper()
	s, err := Open(ctx, root)
	must(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func searchIs(t *testing.T, s *Store, text, project, docket string, want ...string) {
	t.Helper()
	got, err := s.Search(ctx, text, project, docket)
	must(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("search %q: got %v, want %v", text, got, want)
	}
}

func TestSQLite(t *testing.T) {
	root := t.TempDir()
	s := openTest(t, root)
	var mode, version string
	must(t, s.db.QueryRow("PRAGMA journal_mode").Scan(&mode))
	must(t, s.db.QueryRow("SELECT sqlite_version()").Scan(&version))
	t.Logf("SQLite %s, journal_mode=%s", version, mode)
	if mode != "wal" {
		t.Fatal(mode)
	}
	// Keep both checked-out simultaneously to verify connection-local settings.
	a, err := s.db.Conn(ctx)
	must(t, err)
	defer a.Close()
	b, err := s.db.Conn(ctx)
	must(t, err)
	defer b.Close()
	for _, pragma := range []struct {
		name string
		want int
	}{{"foreign_keys", 1}, {"synchronous", 2}, {"busy_timeout", 200}, {"user_version", 1}} {
		for _, c := range []*sql.Conn{a, b} {
			var got int
			must(t, c.QueryRowContext(ctx, "PRAGMA "+pragma.name).Scan(&got))
			if got != pragma.want {
				t.Fatalf("%s=%d, want %d", pragma.name, got, pragma.want)
			}
		}
	}
	_, err = b.ExecContext(ctx, "INSERT INTO audit VALUES('missing',1)")
	var se *sqlite.Error
	if !errors.As(err, &se) || se.Code() != 787 { // SQLITE_CONSTRAINT_FOREIGNKEY
		t.Fatalf("expected FK rejection, got %v", err)
	}
	must(t, a.Close())
	must(t, b.Close())
	must(t, s.Save(ctx, "a", "p", "d", 0, "# alpha OR beta"))
	must(t, s.Save(ctx, "b", "q", "d", 0, "# alpha beta"))
	searchIs(t, s, `alpha "OR" beta`, "", "", "a")
	searchIs(t, s, "alpha", "q", "d", "b")
	searchIs(t, s, "alpha", "q", "other")
	must(t, s.Save(ctx, "a", "p", "d", 1, "# new"))
	searchIs(t, s, "alpha", "", "", "b")
	_, err = s.db.Exec("DELETE FROM search")
	must(t, err)
	s = openTest(t, root)
	must(t, s.Rebuild(ctx))
	searchIs(t, s, "new", "", "", "a")
	_, err = s.db.Exec("PRAGMA user_version=2")
	must(t, err)
	if newer, err := Open(ctx, root); err == nil {
		newer.Close()
		t.Fatal("opened unsupported newer schema")
	}
}

func TestMigrationRollback(t *testing.T) {
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "docket.sqlite"))
	must(t, err)
	defer db.Close()
	_, err = db.Exec("CREATE TABLE search (collision TEXT)")
	must(t, err)
	if s, err := Open(ctx, root); err == nil {
		s.Close()
		t.Fatal("migration unexpectedly succeeded over existing table")
	}
	var version, partial int
	must(t, db.QueryRow("PRAGMA user_version").Scan(&version))
	must(t, db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name IN ('documents','revisions','audit')`).Scan(&partial))
	if version != 0 || partial != 0 {
		t.Fatalf("partial migration: version=%d tables=%d", version, partial)
	}
	_, err = db.Exec("DROP TABLE search")
	must(t, err)
	s := openTest(t, root)
	must(t, s.Save(ctx, "a", "p", "d", 0, "# clean migration"))
}

func TestStorageChild(t *testing.T) {
	root, mode := os.Getenv("DOCKET_TEST_ROOT"), os.Getenv("DOCKET_TEST_MODE")
	if root == "" {
		return
	}
	s := openTest(t, root)
	switch mode {
	case "lock":
		must(t, s.locked(ctx, func() error {
			fmt.Println("ready")
			_, err := io.Copy(io.Discard, os.Stdin)
			if err != nil {
				return err
			}
			return nil
		}))
		must(t, s.Save(ctx, "a", "p", "d", 1, "# winner"))
	case "busy":
		tx, err := s.db.Begin()
		must(t, err)
		defer tx.Rollback()
		_, err = tx.Exec("UPDATE documents SET docket='uncommitted' WHERE id='a'")
		must(t, err)
		fmt.Println("ready")
		_, err = io.Copy(io.Discard, os.Stdin)
		must(t, err)
	default:
		err := s.save(ctx, "a", "p", "d", 1, "# unsaved", func(stage string) {
			if stage == mode {
				p, err := os.FindProcess(os.Getpid())
				must(t, err)
				must(t, p.Kill())
				os.Exit(97) // If SIGKILL did not take effect, fail the parent assertion.
			}
		})
		t.Fatalf("crash hook not reached: %v", err)
	}
}

func child(t *testing.T, root, mode string) *exec.Cmd {
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(deadline, os.Args[0], "-test.run=^TestStorageChild$")
	cmd.Env = append(os.Environ(), "DOCKET_TEST_ROOT="+root, "DOCKET_TEST_MODE="+mode)
	return cmd
}

func hold(t *testing.T, root, mode string) func() {
	t.Helper()
	cmd := child(t, root, mode)
	in, err := cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	cmd.Stderr = os.Stderr
	must(t, cmd.Start())
	waited := false
	t.Cleanup(func() {
		if !waited {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	reader := bufio.NewReader(out)
	line, err := reader.ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("child not ready: %q %v", line, err)
	}
	return func() {
		must(t, in.Close())
		output, err := io.ReadAll(reader)
		must(t, err)
		err = cmd.Wait()
		waited = true
		if err != nil {
			t.Fatalf("child: %v\n%s", err, output)
		}
	}
}

func TestTwoProcesses(t *testing.T) {
	root := t.TempDir()
	s := openTest(t, root)
	must(t, s.Save(ctx, "a", "p", "d", 0, "# base"))
	release := hold(t, root, "lock")
	deadline, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
	defer cancel()
	if err := s.Save(deadline, "a", "p", "d", 1, "# loser"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wanted canceled lock wait, got %v", err)
	}
	release()
	var stale *Conflict
	if err := s.Save(ctx, "a", "p", "d", 1, "# loser"); !errors.As(err, &stale) || stale.Actual != 2 || stale.Expected != 1 {
		t.Fatalf("wanted stale-base conflict, got %v", err)
	}
	release = hold(t, root, "busy")
	// A separate process has an uncommitted write, but a WAL reader still sees the committed state.
	searchIs(t, s, "winner", "p", "d", "a")
	start := time.Now()
	_, err := s.db.Exec("UPDATE documents SET docket='blocked'")
	var se *sqlite.Error
	elapsed := time.Since(start)
	t.Logf("SQLite busy after %s: %v", elapsed, err)
	if !errors.As(err, &se) || se.Code() != 5 || elapsed < 150*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("wanted bounded SQLITE_BUSY, got %v after %s", err, elapsed)
	}
	release()
	must(t, s.Save(ctx, "a", "p", "d", 2, "# retry"))
}

func TestCrashRecovery(t *testing.T) {
	for _, stage := range []string{"staged", "published", "uncommitted", "committed"} {
		t.Run(stage, func(t *testing.T) {
			root := t.TempDir()
			s := openTest(t, root)
			must(t, s.Save(ctx, "a", "p", "d", 0, "# base"))
			must(t, s.Close())
			output, err := child(t, root, stage).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("expected SIGKILL: %v\n%s", err, output)
			}
			s = openTest(t, root)
			got, body, err := s.Read(ctx, "a")
			must(t, err)
			findings, err := s.Inspect(ctx)
			must(t, err)
			var audit int
			must(t, s.db.QueryRow("SELECT count(*) FROM audit").Scan(&audit))
			if stage == "committed" {
				if got != 2 || body != "# unsaved" || audit != 2 || len(findings) != 0 {
					t.Fatalf("committed: revision=%d body=%q audit=%d findings=%v", got, body, audit, findings)
				}
				searchIs(t, s, "unsaved", "", "", "a")
				return
			}
			if got != 1 || body != "# base" || audit != 1 || len(findings) != 1 ||
				findings[0].Kind != "interrupted" || findings[0].Detail != "verified unsaved revision" {
				t.Fatalf("interrupted: revision=%d body=%q audit=%d findings=%v", got, body, audit, findings)
			}
			searchIs(t, s, "unsaved", "", "")
			searchIs(t, s, "base", "", "", "a")
			must(t, s.Save(ctx, "a", "p", "d", 1, "# reconciled"))
			data, err := os.ReadFile(filepath.Join(root, findings[0].Path))
			must(t, err)
			if string(data) != "# unsaved" {
				t.Fatal("retry did not preserve recovered content")
			}
		})
	}
}

func TestIntegrity(t *testing.T) {
	root := t.TempDir()
	s := openTest(t, root)
	must(t, s.Save(ctx, "a", "p", "d", 0, "# history"))
	must(t, s.Save(ctx, "a", "p", "d", 1, "# current"))
	var old, current string
	must(t, s.db.QueryRow("SELECT path FROM revisions WHERE version=1").Scan(&old))
	must(t, s.db.QueryRow("SELECT path FROM revisions WHERE version=2").Scan(&current))
	data, err := os.ReadFile(filepath.Join(root, old))
	must(t, err)
	if string(data) != "# history" {
		t.Fatal("prior revision changed")
	}
	must(t, os.Remove(filepath.Join(root, old)))
	must(t, os.Chmod(filepath.Join(root, current), 0600))
	must(t, os.WriteFile(filepath.Join(root, current), []byte("# modified externally"), 0600))
	_, _, err = s.Read(ctx, "a")
	var integrity *IntegrityError
	if !errors.As(err, &integrity) {
		t.Fatalf("wanted integrity failure, got %v", err)
	}
	findings, err := s.Inspect(ctx)
	must(t, err)
	if len(findings) != 2 || findings[0].Path != old || findings[1].Path != current ||
		findings[0].Kind != "integrity" || findings[1].Kind != "integrity" {
		t.Fatalf("expected missing and modified revisions: %v", findings)
	}
	if err := s.Rebuild(ctx); !errors.As(err, &integrity) {
		t.Fatalf("wanted rebuild to reject modified file, got %v", err)
	}
	searchIs(t, s, "current", "", "", "a")
}
