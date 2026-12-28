package workspace

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openDocumentStore(t *testing.T, root string) *Store {
	t.Helper()
	s, err := Open(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func documentFixture(t *testing.T) (string, *Store, string) {
	t.Helper()
	root := t.TempDir()
	s := openDocumentStore(t, root)
	p, err := s.AddProject(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(t.Context(), p.ID, "Documents")
	if err != nil {
		t.Fatal(err)
	}
	return root, s, d.ID
}

func TestDocumentMigrationFromV1(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "docket.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
CREATE TABLE projects (id TEXT PRIMARY KEY NOT NULL, path TEXT NOT NULL UNIQUE) STRICT;
CREATE TABLE dockets (id TEXT PRIMARY KEY NOT NULL, project_id TEXT NOT NULL REFERENCES projects(id), title TEXT NOT NULL) STRICT;
CREATE TABLE activity (sequence INTEGER PRIMARY KEY, action TEXT NOT NULL, target TEXT NOT NULL, occurred_at TEXT NOT NULL) STRICT;
INSERT INTO projects VALUES ('project', '/old');
INSERT INTO dockets VALUES ('old-docket', 'project', 'Old title');
INSERT INTO activity VALUES (1, 'docket.create', 'old-docket', 'old time');
PRAGMA user_version = 1;`)
	closeErr := db.Close()
	if err := errors.Join(err, closeErr); err != nil {
		t.Fatal(err)
	}
	s := openDocumentStore(t, root)
	got, err := s.Show(ctx, "old-docket")
	if err != nil || got.Title != "Old title" {
		t.Fatalf("old docket = %+v, %v", got, err)
	}
	if _, err := s.SaveDocument(ctx, got.ID, "spec", 0, "# Spec"); err != nil {
		t.Fatal(err)
	}
	var version, count int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("version = %d, %v", version, err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM activity").Scan(&count); err != nil || count != 2 {
		t.Fatalf("activity count = %d, %v", count, err)
	}
}

func TestDocumentStaleWriter(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	other := openDocumentStore(t, root)
	if _, err := s.SaveDocument(ctx, id, "note", 0, "# Original"); err != nil {
		t.Fatal(err)
	}
	base, err := other.ReadDocument(ctx, id, "note")
	if err != nil {
		t.Fatal(err)
	}
	want, err := s.SaveDocument(ctx, id, "note", base.Revision, "# Updated\n")
	if err != nil || want.Revision != 2 {
		t.Fatalf("save = %+v, %v", want, err)
	}
	if _, err := other.SaveDocument(ctx, id, "note", base.Revision, "stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save = %v", err)
	}
	if _, err := other.SaveDocument(ctx, id, "spec", 0, "different kind"); err != nil {
		t.Fatal(err)
	}
	reopened := openDocumentStore(t, root)
	if got, err := reopened.ReadDocument(ctx, id, "note"); err != nil || got != want {
		t.Fatalf("read = %+v, %v; want %+v", got, err, want)
	}
	var originalPath string
	if err := s.db.QueryRowContext(ctx, `SELECT path FROM document_revisions WHERE docket_id = ? AND kind = 'note' AND revision = 1`, id).Scan(&originalPath); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(root, originalPath)); err != nil || string(body) != base.Body {
		t.Fatalf("original Markdown = %q, %v", body, err)
	}
	var saves int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM activity WHERE action LIKE 'document.%.save'`).Scan(&saves); err != nil || saves != 3 {
		t.Fatalf("save activity count = %d, %v", saves, err)
	}
	if paths, err := reopened.RecoverableDocumentPaths(ctx); err != nil || len(paths) != 0 {
		t.Fatalf("unexpected recovery paths %v, %v", paths, err)
	}
}

func TestDocumentConcurrentWriters(t *testing.T) {
	root, first, id := documentFixture(t)
	second := openDocumentStore(t, root)
	ctx := t.Context()
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, s := range []*Store{first, second} {
		go func() {
			<-start
			_, err := s.SaveDocument(ctx, id, "note", 0, []string{"first", "second"}[i])
			results <- err
		}()
	}
	close(start)
	var saved, conflicts int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			saved++
		case errors.Is(err, ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if saved != 1 || conflicts != 1 {
		t.Fatalf("saved = %d, conflicts = %d; want one each", saved, conflicts)
	}
}

func TestDocumentPublicationRollbackAndRecovery(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	original, err := s.SaveDocument(ctx, id, "spec", 0, "committed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER fail_audit BEFORE INSERT ON activity
BEGIN SELECT RAISE(ABORT, 'injected audit failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDocument(ctx, id, "spec", 1, "uncommitted"); err == nil || !strings.Contains(err.Error(), "injected audit failure") {
		t.Fatalf("injected failure = %v", err)
	}
	s = openDocumentStore(t, root)
	if got, err := s.ReadDocument(ctx, id, "spec"); err != nil || got != original {
		t.Fatalf("read after rollback = %+v, %v", got, err)
	}
	before, err := s.RecoverableDocumentPaths(ctx)
	if err != nil || len(before) != 1 {
		t.Fatalf("recovery paths = %v, %v", before, err)
	}
	if _, err := s.db.ExecContext(ctx, `DROP TRIGGER fail_audit`); err != nil {
		t.Fatal(err)
	}
	if d, err := s.SaveDocument(ctx, id, "spec", 1, "retry"); err != nil || d.Revision != 2 {
		t.Fatalf("retry = %+v, %v", d, err)
	}
	after, err := s.RecoverableDocumentPaths(ctx)
	if err != nil || len(after) != 1 || after[0] != before[0] {
		t.Fatalf("recovery paths after retry = %v, %v", after, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, after[0])); err != nil || string(data) != "uncommitted" {
		t.Fatalf("recoverable Markdown = %q, %v", data, err)
	}
}

func TestDocumentValidationAndIntegrity(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	for _, tc := range []struct {
		kind string
		base int
		body string
	}{
		{"../note", 0, ""},
		{"note", -1, ""},
		{"note", 0, "\xff"},
		{"note", 0, strings.Repeat("é", MaxDocumentBytes/2+1)},
	} {
		if _, err := s.SaveDocument(ctx, id, tc.kind, tc.base, tc.body); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid save = %v", err)
		}
	}
	if _, err := s.SaveDocument(ctx, "missing", "note", 0, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing docket = %v", err)
	}
	if _, err := s.ReadDocument(ctx, id, "note"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing document = %v", err)
	}
	if _, err := s.SaveDocument(ctx, id, "note", 0, strings.Repeat("é", MaxDocumentBytes/2)); err != nil {
		t.Fatal(err)
	}
	var rel string
	if err := s.db.QueryRowContext(ctx, "SELECT path FROM document_revisions").Scan(&rel); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, rel)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadDocument(ctx, id, "note"); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("changed body = %v", err)
	}
	if _, err := s.SaveDocument(ctx, id, "note", 1, "replacement"); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("save over changed body = %v", err)
	}
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadDocument(ctx, id, "note"); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("missing body = %v", err)
	}
}
