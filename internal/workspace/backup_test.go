package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	// Keep a reader on the pre-save snapshot so the saves really depend on WAL.
	if _, err := s.db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	reader, err := openDatabase(root, "ro")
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
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM activity").Scan(&count); err != nil {
		t.Fatal(err)
	}
	history := []string{"# First", "# Second"}
	for i, body := range history {
		if _, err := s.SaveDocument(ctx, id, "note", i, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte("not part of snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	orphan, err := s.publishDocument(Document{DocketID: id, Kind: "note", Revision: 3, Body: "recoverable"})
	if err != nil {
		t.Fatal(err)
	}

	base := t.TempDir()
	backup, restored := filepath.Join(base, "backup #%"), filepath.Join(base, "restored")
	if err := s.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := Restore(ctx, backup, restored); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{backup, restored} {
		for _, name := range []string{"config.json", orphan, databaseName + "-wal", databaseName + "-shm"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s in %s: want absent, got %v", name, dir, err)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, orphan)); err != nil || string(b) != "recoverable" {
		t.Fatalf("source recoverable bytes = %q, %v", b, err)
	}
	other := openDocumentStore(t, restored)
	got, err := other.ReadDocument(ctx, id, "note")
	if err != nil || got.Revision != 2 || got.Body != history[1] {
		t.Fatalf("restored current document = %+v, %v", got, err)
	}
	for i, body := range history {
		var original, restoredPath string
		for _, entry := range []struct {
			store *Store
			path  *string
		}{{s, &original}, {other, &restoredPath}} {
			if err := entry.store.db.QueryRowContext(ctx, "SELECT path FROM document_revisions WHERE revision = ?", i+1).Scan(entry.path); err != nil {
				t.Fatal(err)
			}
		}
		b, err := os.ReadFile(filepath.Join(restored, restoredPath))
		if err != nil || string(b) != body || restoredPath != original {
			t.Fatalf("revision %d: path %q (want %q), body %q, error %v", i+1, restoredPath, original, b, err)
		}
	}
	audit := func(store *Store) [][4]string {
		rows, err := store.db.QueryContext(ctx, "SELECT sequence, action, target, occurred_at FROM activity ORDER BY sequence")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var entries [][4]string
		for rows.Next() {
			var e [4]string
			if err := rows.Scan(&e[0], &e[1], &e[2], &e[3]); err != nil {
				t.Fatal(err)
			}
			entries = append(entries, e)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return entries
	}
	if got, want := audit(other), audit(s); len(want) != 4 || !reflect.DeepEqual(got, want) {
		t.Fatalf("restored audit = %v, source = %v", got, want)
	}
}

func TestBackupRestoreRefuseExistingDestination(t *testing.T) {
	root, s, _ := documentFixture(t)
	ctx := t.Context()
	destination := t.TempDir()
	backup := filepath.Join(t.TempDir(), "backup")
	if err := s.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(destination, "keep")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, destination); !errors.Is(err, os.ErrExist) {
		t.Fatalf("backup to existing destination: %v", err)
	}
	if err := Restore(ctx, backup, destination); !errors.Is(err, os.ErrExist) {
		t.Fatalf("restore to existing destination: %v", err)
	}
	if err := s.Backup(ctx, filepath.Join(root, "inside")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("backup inside live source: %v", err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "keep" {
		t.Fatalf("existing destination was changed: %q, %v", got, err)
	}
}

func TestBackupRestoreRejectCorruption(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	for i := 0; i < 2; i++ {
		if _, err := s.SaveDocument(ctx, id, "spec", i, "original"); err != nil {
			t.Fatal(err)
		}
	}
	var historical string
	if err := s.db.QueryRowContext(ctx, "SELECT path FROM document_revisions WHERE revision = 1").Scan(&historical); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	corrupt := func(path string) {
		t.Helper()
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{historical, databaseName} {
		backup := filepath.Join(t.TempDir(), "backup")
		if err := s.Backup(ctx, backup); err != nil {
			t.Fatal(err)
		}
		corrupt(filepath.Join(backup, name))
		dst := filepath.Join(base, "restore-"+filepath.Base(name))
		if err := Restore(ctx, backup, dst); !errors.Is(err, ErrIntegrity) || !strings.Contains(err.Error(), "incomplete") {
			t.Fatalf("restore with corrupt %q: %v", name, err)
		}
	}
	corrupt(filepath.Join(root, historical))
	dst := filepath.Join(base, "backup")
	if err := s.Backup(ctx, dst); !errors.Is(err, ErrIntegrity) || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("backup with changed historical revision: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, backupManifest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed backup published a manifest: %v", err)
	}
}

func TestFailedSnapshotDoesNotDeleteReplacementDestination(t *testing.T) {
	source, parent := t.TempDir(), t.TempDir()
	dst := filepath.Join(parent, "snapshot")
	sentinel := filepath.Join(dst, "keep")
	copyErr := errors.New("copy failed")
	err := newSnapshotDirectory(t.Context(), source, dst, func(path string) error {
		if err := os.Rename(path, filepath.Join(parent, "moved")); err != nil {
			return err
		}
		if err := os.Mkdir(path, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
			return err
		}
		return copyErr
	})
	if !errors.Is(err, copyErr) || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("snapshot error = %v", err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "keep" {
		t.Fatalf("replacement destination was changed: %q, %v", got, err)
	}
}

func TestBackupRespectsWriterReservation(t *testing.T) {
	root, s, _ := documentFixture(t)
	ctx := t.Context()
	other := openDocumentStore(t, root)
	tx, err := other.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Bound the attempted backup's wait without a timing-dependent assertion.
	s.db.SetMaxOpenConns(1)
	if _, err := s.db.ExecContext(ctx, "PRAGMA busy_timeout=0"); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "backup")
	if err := s.Backup(ctx, dst); err == nil {
		t.Fatal("backup succeeded while another Store held the writer")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, dst); !errors.Is(err, os.ErrExist) {
		t.Fatalf("backup reused a failed destination: %v", err)
	}
	if err := s.Backup(ctx, filepath.Join(t.TempDir(), "retry")); err != nil {
		t.Fatal(err)
	}
}

func TestBackupRestoreRejectSymlinkedRevision(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	const body = "same digest, unsafe path"
	if _, err := s.SaveDocument(ctx, id, "note", 0, body); err != nil {
		t.Fatal(err)
	}
	var path string
	if err := s.db.QueryRowContext(ctx, "SELECT path FROM document_revisions").Scan(&path); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	backup := filepath.Join(base, "backup")
	if err := s.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, backup} {
		revisionDir := filepath.Dir(filepath.Join(dir, path))
		alternate := revisionDir + "-moved"
		if err := os.Rename(revisionDir, alternate); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(alternate, revisionDir); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	if err := s.Backup(ctx, filepath.Join(base, "copy")); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("backup of symlinked revision directory: %v", err)
	}
	if err := Restore(ctx, backup, filepath.Join(base, "restore")); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("restore of symlinked revision directory: %v", err)
	}
}
