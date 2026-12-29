package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/0xkhdr/docket/internal/workspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestReadOnlyProjectSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	store, err := workspace.Open(ctx, root)
	must(t, err)
	defer store.Close()
	project, err := store.AddProject(ctx, t.TempDir())
	must(t, err)
	other, err := store.AddProject(ctx, t.TempDir())
	must(t, err)
	first, err := store.Create(ctx, project.ID, "Alpha")
	must(t, err)
	second, err := store.Create(ctx, project.ID, "Beta")
	must(t, err)
	foreign, err := store.Create(ctx, other.ID, "Foreign title")
	must(t, err)
	body := strings.Repeat("a", maxDocumentBytes-1) + "€ and more"
	_, err = store.SaveDocument(ctx, first.ID, "note", 0, body)
	must(t, err)
	_, err = store.SaveDocument(ctx, first.ID, "spec", 0, "spec body")
	must(t, err)
	_, err = store.SaveDocument(ctx, foreign.ID, "note", 0, "foreign note")
	must(t, err)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, root, project.ID, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	must(t, err)
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	must(t, err)
	want := map[string]bool{"list_dockets": true, "show_docket": true, "get_docket_context": true}
	for _, tool := range tools.Tools {
		if !want[tool.Name] || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("unexpected tool: %+v", tool)
		}
		delete(want, tool.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing tools: %v", want)
	}
	if result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: saveNoteTool, Arguments: saveNoteInput{
		DocketID: first.ID, ExpectedRevision: 1, Body: "denied", IdempotencyKey: "test",
	}}); err == nil && (result == nil || !result.IsError) {
		t.Fatal("read-only session accepted a note save")
	}

	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		must(t, err)
		return result
	}
	var page listOutput
	decode(t, call("list_dockets", map[string]any{"limit": 1}), &page)
	if !reflect.DeepEqual(page.Dockets, []workspace.Docket{first}) || page.NextOffset == nil || *page.NextOffset != 1 {
		t.Fatalf("unexpected first page: %+v", page)
	}
	next := *page.NextOffset
	page = listOutput{}
	decode(t, call("list_dockets", map[string]any{"limit": 1, "offset": next}), &page)
	if !reflect.DeepEqual(page.Dockets, []workspace.Docket{second}) || page.NextOffset != nil {
		t.Fatalf("unexpected second page: %+v", page)
	}

	var shown workspace.Docket
	decode(t, call("show_docket", map[string]any{"docket_id": first.ID}), &shown)
	if shown != first {
		t.Fatalf("unexpected Docket: %+v", shown)
	}
	var base, expanded, missing contextOutput
	decode(t, call("get_docket_context", map[string]any{"docket_id": first.ID}), &base)
	if base.Docket != first || base.Note != nil || base.Spec != nil {
		t.Fatalf("documents must be opt-in: %+v", base)
	}
	decode(t, call("get_docket_context", map[string]any{"docket_id": first.ID, "include_note": true, "include_spec": true}), &expanded)
	if expanded.Note == nil || expanded.Note.Revision != 1 || !expanded.Note.Truncated ||
		len(expanded.Note.Body) != maxDocumentBytes-1 || !utf8.ValidString(expanded.Note.Body) {
		t.Fatal("expected a bounded, UTF-8 note preview with revision")
	}
	if expanded.Spec == nil || expanded.Spec.Body != "spec body" || expanded.Spec.Truncated {
		t.Fatalf("unexpected spec preview: %+v", expanded.Spec)
	}
	decode(t, call("get_docket_context", map[string]any{"docket_id": second.ID, "include_note": true}), &missing)
	if missing.Docket != second || missing.Note != nil {
		t.Fatalf("unexpected context for Docket without a note: %+v", missing)
	}

	for _, name := range []string{"show_docket", "get_docket_context"} {
		args := map[string]any{"docket_id": foreign.ID}
		if name == "get_docket_context" {
			args["include_note"] = true
		}
		denied := call(name, args)
		args["docket_id"] = strings.Repeat("0", 32)
		absent := call(name, args)
		if !denied.IsError || denied.StructuredContent != nil || !reflect.DeepEqual(denied, absent) {
			t.Fatalf("%s disclosed information about an out-of-scope Docket: %+v", name, denied)
		}
	}
	if !call("get_docket_context", map[string]any{"docket_id": "../../outside", "include_spec": true}).IsError ||
		!call("list_dockets", map[string]any{"limit": maxPageSize + 1}).IsError ||
		!call("list_dockets", map[string]any{"project_id": other.ID}).IsError {
		t.Fatal("invalid arguments must be rejected")
	}
	must(t, session.Close())
	select {
	case err := <-done:
		must(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestLaunchRequiresExistingWorkspaceAndExplicitProject(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	// A nil transport must never be reached on failed startup.
	if err := serve(ctx, root, "", nil); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("no project: %v", err)
	}
	unknown := strings.Repeat("0", 32)
	if err := serve(ctx, root, unknown, nil); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("no workspace: %v", err)
	}
	store, err := workspace.Open(ctx, root)
	must(t, err)
	must(t, store.Close())
	if err := serve(ctx, root, unknown, nil); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("unknown project: %v", err)
	}
}

func decode(t *testing.T, result *mcp.CallToolResult, out any) {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool error: %v", result.Content)
	}
	body, err := json.Marshal(result.StructuredContent)
	must(t, err)
	must(t, json.Unmarshal(body, out))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
