package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStageOneSnapshotMigration(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	original := filepath.Join(base, "original")
	require(t, 0, os.Mkdir(original, 0700))
	root, err := os.OpenRoot(original)
	require(t, root, err)
	file := filepath.Join(original, databaseName)
	f, err := os.Create(file)
	require(t, f, err)
	require(t, 0, f.Close())
	info, err := root.Lstat(databaseName)
	require(t, info, err)
	legacy := &Store{root: root, path: original, dbInfo: info}
	db, err := openGuardedDB(file, "rw", legacy.checkIdentity)
	require(t, db, err)
	legacy.db = db
	defer legacy.Close()
	_, err = db.ExecContext(ctx, schemaV1)
	require(t, 0, err)
	_, err = db.ExecContext(ctx, "PRAGMA journal_mode=WAL")
	require(t, 0, err)
	p, err := legacy.CreateProject(ctx, "Legacy project")
	require(t, p, err)
	d, err := legacy.CreateDocket(ctx, p.ID, "Legacy task")
	require(t, d, err)
	doc, err := legacy.SaveDocument(ctx, d.ID, Note, 0, "# Legacy note")
	require(t, doc, err)
	bundle := filepath.Join(base, "bundle")
	require(t, 0, legacy.Backup(ctx, bundle))
	destination := filepath.Join(base, "restored")
	require(t, 0, Restore(ctx, bundle, destination))

	s, err := OpenExisting(ctx, destination)
	require(t, s, err)
	defer s.Close()
	got, err := s.Resume(ctx, d.ID)
	if require(t, got, err).Task.State != "active" || len(got.Documents) != 1 || got.Documents[0] != doc {
		t.Fatalf("unexpected migrated context: %+v", got)
	}
	if _, err := s.TransitionTask(ctx, d.ID, "archived"); !errors.Is(err, ErrState) {
		t.Fatalf("archive before complete: %v", err)
	}
	if _, err := s.AddItem(ctx, p.ID, "plan", "not a task"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("accepted plan for project: %v", err)
	}
}

func TestSearchUsesCurrentDocuments(t *testing.T) {
	s, p, d := fixture(t)
	ctx := t.Context()
	for _, edit := range []struct {
		kind, body string
		expected   int
	}{
		{Note, "previous-only", 0},
		{Note, "A Shared Match", 1},
		{Spec, "Another shared match", 0},
	} {
		doc, err := s.SaveDocument(ctx, d.ID, edit.kind, edit.expected, edit.body)
		require(t, doc, err)
	}
	old, err := s.Search(ctx, "previous-only")
	if len(require(t, old, err)) != 0 {
		t.Fatalf("historical text matched: %+v", old)
	}
	hits, err := s.Search(ctx, "SHARED MATCH")
	if len(require(t, hits, err)) != 1 || hits[0].ProjectID != p.ID || hits[0].ID != d.ID ||
		len(hits[0].Matches) != 2 || hits[0].Matches[0] != Note || hits[0].Matches[1] != Spec {
		t.Fatalf("unexpected hits: %+v", hits)
	}
}
