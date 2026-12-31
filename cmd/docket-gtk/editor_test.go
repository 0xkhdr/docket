//go:build linux && cgo && gtk4

package main

import (
	"errors"
	"testing"

	"github.com/0xkhdr/docket/internal/workspace"
)

func TestNoteEditorKeepsExpectedRevisionAfterConflict(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := workspace.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project, err := store.AddProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docket, err := store.Create(ctx, project.ID, "Prototype note")
	if err != nil {
		t.Fatal(err)
	}
	editor := noteEditor{store: store, id: docket.ID}
	if _, err := editor.load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := editor.save(ctx, "desktop"); err != nil {
		t.Fatal(err)
	}
	cli, err := workspace.OpenExisting(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if _, err := cli.SaveDocument(ctx, docket.ID, "note", 1, "cli"); err != nil {
		t.Fatal(err)
	}
	if err := editor.save(ctx, "stale draft"); !errors.Is(err, workspace.ErrConflict) || editor.revision != 1 {
		t.Fatalf("expected unchanged revision and conflict: revision %d, %v", editor.revision, err)
	}
	if text, err := editor.load(ctx); err != nil || text != "cli" || editor.revision != 2 {
		t.Fatalf("reloaded text %q at revision %d: %v", text, editor.revision, err)
	}
}
