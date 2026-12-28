package workspace

import (
	"errors"
	"testing"
)

func TestWorkspaceReopen(t *testing.T) {
	ctx := t.Context()
	root, path := t.TempDir(), t.TempDir()
	s, err := Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.AddProject(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.AddProject(ctx, path)
	if err != nil || duplicate != p {
		t.Fatalf("duplicate: got %+v, %v; want %+v", duplicate, err, p)
	}
	if _, err := s.Create(ctx, "missing", "Not saved"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing project: %v", err)
	}
	d, err := s.Create(ctx, p.ID, "  First Docket  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Show(ctx, d.ID)
	if err != nil || got != d || got.Title != "First Docket" || got.ProjectID != p.ID {
		t.Fatalf("reopened Docket = %+v, %v", got, err)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM activity").Scan(&count); err != nil || count != 2 {
		t.Fatalf("activity count = %d, %v; want two actual mutations", count, err)
	}
}
