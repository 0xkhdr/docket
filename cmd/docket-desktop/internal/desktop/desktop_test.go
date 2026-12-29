package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/0xkhdr/docket/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestDesktopSharedWorkspace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := workspace.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	desktop := &Desktop{store: store, path: dir}
	project, err := desktop.AddProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docket, err := desktop.CreateDocket(ctx, project.ID, "<demo>")
	if err != nil {
		t.Fatal(err)
	}

	// Use a separate connection through the same service used by the CLI.
	headless, err := workspace.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer headless.Close()
	if projects, err := headless.ListProjects(ctx); err != nil || len(projects) != 1 || projects[0] != project {
		t.Fatalf("headless projects = %v, %v", projects, err)
	}
	if dockets, err := desktop.ListDockets(ctx, project.ID); err != nil || len(dockets) != 1 || dockets[0] != docket {
		t.Fatalf("desktop Dockets = %v, %v", dockets, err)
	}
	if _, err := desktop.ReadDocument(ctx, "unknown", "note"); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("read document for unknown Docket: %v", err)
	}
	for _, kind := range []string{"note", "spec"} {
		initial, err := desktop.ReadDocument(ctx, docket.ID, kind)
		if err != nil || initial.Revision != 0 || initial.Body != "" {
			t.Fatalf("new %s = %+v, %v", kind, initial, err)
		}
		text := "<script>workspace marker</script>"
		saved, err := desktop.SaveDocument(ctx, docket.ID, kind, initial.Revision, text)
		if err != nil || saved.Revision != 1 {
			t.Fatalf("save %s = %+v, %v", kind, saved, err)
		}
		if doc, err := headless.ReadDocument(ctx, docket.ID, kind); err != nil || doc != saved || doc.Body != text {
			t.Fatalf("headless read %s = %+v, %v", kind, doc, err)
		}
		updated, err := headless.SaveDocument(ctx, docket.ID, kind, saved.Revision, text+" updated")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := desktop.SaveDocument(ctx, docket.ID, kind, saved.Revision, "stale draft"); !errors.Is(err, workspace.ErrConflict) {
			t.Fatalf("stale %s save: %v", kind, err)
		}
		if doc, err := desktop.ReadDocument(ctx, docket.ID, kind); err != nil || doc != updated {
			t.Fatalf("desktop reload %s = %+v, %v", kind, doc, err)
		}
	}
	if matches, err := desktop.Search(ctx, "workspace marker"); err != nil ||
		len(matches) != 2 || matches[0].Kind != "note" || matches[1].Kind != "spec" ||
		matches[0].DocketID != docket.ID || matches[1].DocketID != docket.ID {
		t.Fatalf("desktop search = %v, %v", matches, err)
	}
	archived, err := headless.ArchiveDocket(ctx, docket.ID, docket.Version, "Archive from CLI service")
	if err != nil {
		t.Fatal(err)
	}
	if dockets, err := desktop.ListDockets(ctx, project.ID); err != nil || len(dockets) != 0 {
		t.Fatalf("desktop must hide archived Dockets: %v, %v", dockets, err)
	}
	if matches, err := desktop.Search(ctx, "workspace marker"); err != nil || len(matches) != 0 {
		t.Fatalf("desktop must hide archived search matches: %v, %v", matches, err)
	}
	restored, err := headless.RestoreDocket(ctx, docket.ID, archived.Version, "Restore from CLI service")
	if err != nil {
		t.Fatal(err)
	}
	if dockets, err := desktop.ListDockets(ctx, project.ID); err != nil || len(dockets) != 1 || dockets[0] != restored {
		t.Fatalf("desktop must list restored Docket: %v, %v", dockets, err)
	}
}

func TestWailsNamedBinding(t *testing.T) {
	// Binding registration logs through Wails's app singleton, but does not
	// need to start a graphical event loop or create a window.
	application.New(application.Options{Name: "Docket binding test"})
	bindings := application.NewBindings(nil, nil)
	store, err := workspace.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := bindings.Add(application.NewService(&Desktop{store: store})); err != nil {
		t.Fatal(err)
	}
	method := bindings.Get(&application.CallOptions{MethodName: "github.com/0xkhdr/docket/cmd/docket-desktop/internal/desktop.Desktop.ListProjects"})
	if method == nil {
		t.Fatal("frontend service method is not bound")
	}
	result, err := method.Call(t.Context(), []json.RawMessage{})
	if err != nil {
		t.Fatal(err)
	}
	if projects, ok := result.([]workspace.Project); !ok || len(projects) != 0 {
		t.Fatalf("unexpected binding result: %#v", result)
	}
}
