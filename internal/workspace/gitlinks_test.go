package workspace

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestGitLinkScopeAndImmutability(t *testing.T) {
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
	other, err := s.AddProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, p.ID, "Git-linked docket")
	if err != nil {
		t.Fatal(err)
	}
	observed := GitObservation{Branch: "topic/local", Worktree: p.Path}
	if _, err := s.GetGitLink(ctx, p.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unattached docket: %v", err)
	}
	if _, err := s.AttachGit(ctx, other.ID, d.ID, GitObservation{Branch: observed.Branch, Worktree: other.Path}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project docket: %v", err)
	}
	for _, path := range []string{other.Path, filepath.Join(p.Path, "child"), p.Path + string(filepath.Separator) + "."} {
		if _, err := s.AttachGit(ctx, p.ID, d.ID, GitObservation{Branch: observed.Branch, Worktree: path}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("wrong worktree %q: %v", path, err)
		}
	}
	want := GitLink{DocketID: d.ID, ProjectID: p.ID, Branch: observed.Branch, Worktree: p.Path, Version: 1}
	for i := 0; i < 2; i++ {
		if got, err := s.AttachGit(ctx, p.ID, d.ID, observed); err != nil || got != want {
			t.Fatalf("attach %d = %+v, %v; want %+v", i, got, err, want)
		}
	}
	if _, err := s.AttachGit(ctx, p.ID, d.ID, GitObservation{Branch: "other", Worktree: p.Path}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("replacement: %v", err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM activity WHERE action = 'git.attach' AND target = ?`, d.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("attachment activity = %d, %v; want 1", count, err)
	}
	reader, err := OpenReadOnly(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if got, err := reader.GetGitLink(ctx, p.ID, d.ID); err != nil || got != want {
		t.Fatalf("read = %+v, %v; want %+v", got, err, want)
	}
	if _, err := reader.GetGitLink(ctx, other.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-project read: %v", err)
	}
}

func TestGitLinkMigrationFromVersion4(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	path := filepath.Join(root, databaseName)
	before := databaseFixture(t, path, legacySchema+documentSchema+decisionSchema+recordSchema+fmt.Sprintf(`
PRAGMA application_id = %d;
PRAGMA user_version = 4;
INSERT INTO projects VALUES ('p', '/registered');
INSERT INTO dockets VALUES ('d', 'p', 'Existing docket');
`, applicationID))
	if s, err := OpenReadOnly(ctx, root); err == nil {
		s.Close()
		t.Fatal("read-only open accepted v4")
	}
	assertDatabaseUnchanged(t, path, before)
	s, err := Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.Show(ctx, "d"); err != nil || got != (Docket{ID: "d", ProjectID: "p", Title: "Existing docket", Stage: "captured", Version: 1}) {
		t.Fatalf("migrated docket = %+v, %v", got, err)
	}
	if _, err := s.GetGitLink(ctx, "p", "d"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("migration should not infer an association: %v", err)
	}
	if _, err := s.AttachGit(ctx, "p", "d", GitObservation{Branch: "main", Worktree: "/registered"}); err != nil {
		t.Fatal(err)
	}
}
