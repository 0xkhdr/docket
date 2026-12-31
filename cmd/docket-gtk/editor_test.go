package main

import (
	"context"
	"errors"
	"testing"

	"github.com/0xkhdr/docket/internal/workspace"
)

func fixture(t *testing.T) (*workspace.Store, *workspace.Store, string, string) {
	t.Helper()
	ctx := context.Background()
	path := t.TempDir()
	open := func() *workspace.Store {
		s, err := workspace.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	s := open()
	p, err := s.CreateProject(ctx, "Example")
	if err != nil {
		t.Fatal(err)
	}
	create := func(name string) string {
		d, err := s.CreateDocket(ctx, p.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	return s, open(), create("First"), create("Second")
}

func TestEditorConflictPreservesDraft(t *testing.T) {
	ctx := context.Background()
	s, other, id, _ := fixture(t)
	e := &editor{store: s}
	if err := e.open(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if e.base.Revision != 0 || e.dirty() {
		t.Fatalf("initial state: %+v", e)
	}
	if err := e.save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := other.ReadDocument(ctx, id, workspace.Note); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("clean save created a revision: %v", err)
	}
	e.draft = "first café\n\n"
	if err := e.save(ctx); err != nil {
		t.Fatal(err)
	}
	restarted := &editor{store: s}
	if err := restarted.open(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	if restarted.draft != "first café\n\n" || restarted.base.Revision != 1 || restarted.dirty() {
		t.Fatalf("reopened state: %+v", restarted)
	}
	e = restarted
	e.draft = "unsaved desktop text"
	if _, err := other.SaveDocument(ctx, id, workspace.Note, 1, "CLI text"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		var conflict *workspace.ConflictError
		if err := e.save(ctx); !errors.As(err, &conflict) || conflict.Expected != 1 || conflict.Current != 2 {
			t.Fatalf("stale save: %v", err)
		}
		if e.draft != "unsaved desktop text" || e.base.Revision != 1 || !e.dirty() {
			t.Fatalf("stale save changed local state: %+v", e)
		}
	}
	doc, err := other.ReadDocument(ctx, id, workspace.Note)
	if err != nil || doc.Revision != 2 || doc.Body != "CLI text" {
		t.Fatalf("stale save changed committed state: %+v, %v", doc, err)
	}
	if err := e.open(ctx, id, false); !errors.Is(err, errUnsaved) {
		t.Fatalf("reload without discard: %v", err)
	}
	if err := e.open(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if e.draft != doc.Body || e.base != doc || e.conflict != nil || e.dirty() {
		t.Fatalf("discard and reload: %+v", e)
	}
	e.draft = "updated after reload"
	if err := e.save(ctx); err != nil || e.base.Revision != 3 || e.dirty() {
		t.Fatalf("save after reload: %+v, %v", e, err)
	}
}

func TestEditorNavigationAndFailuresPreserveState(t *testing.T) {
	ctx := context.Background()
	s, other, first, second := fixture(t)
	e := &editor{store: s}
	if err := e.open(ctx, first, false); err != nil {
		t.Fatal(err)
	}
	e.draft = "keep me"
	if err := e.checkDiscard(false); !errors.Is(err, errUnsaved) {
		t.Fatalf("close without discard: %v", err)
	}
	if err := e.checkDiscard(true); err != nil {
		t.Fatalf("close with discard: %v", err)
	}
	if err := e.open(ctx, second, false); !errors.Is(err, errUnsaved) {
		t.Fatalf("navigation without discard: %v", err)
	}
	if err := e.open(ctx, "not-a-docket", true); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("missing target: %v", err)
	}
	if e.docket.ID != first || e.draft != "keep me" || !e.dirty() {
		t.Fatalf("failed target lost draft: %+v", e)
	}
	if _, err := other.SaveDocument(ctx, second, workspace.Note, 0, "before\x00after"); err != nil {
		t.Fatal(err)
	}
	if err := e.open(ctx, second, true); !errors.Is(err, errNUL) {
		t.Fatalf("incompatible target: %v", err)
	}
	if e.docket.ID != first || e.draft != "keep me" || !e.dirty() {
		t.Fatalf("incompatible target lost draft: %+v", e)
	}
	if _, err := other.SaveDocument(ctx, second, workspace.Note, 1, "second note"); err != nil {
		t.Fatal(err)
	}
	if err := e.open(ctx, second, true); err != nil {
		t.Fatal(err)
	}
	if e.docket.ID != second || e.draft != "second note" || e.dirty() {
		t.Fatalf("navigation did not switch state: %+v", e)
	}
	e.draft = "\xff"
	if err := e.save(ctx); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("invalid save: %v", err)
	}
	if e.draft != "\xff" || !e.dirty() || e.base.Revision != 2 || e.conflict != nil {
		t.Fatalf("failed save changed draft or base: %+v", e)
	}
}
