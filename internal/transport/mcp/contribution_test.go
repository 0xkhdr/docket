package mcp

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/0xkhdr/docket/internal/workspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestContributorProjectSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	store, err := workspace.Open(ctx, root)
	must(t, err)
	defer store.Close()
	project, err := store.AddProject(ctx, t.TempDir())
	must(t, err)
	other, err := store.AddProject(ctx, t.TempDir())
	must(t, err)
	docket, err := store.Create(ctx, project.ID, "Local")
	must(t, err)
	foreign, err := store.Create(ctx, other.ID, "Foreign")
	must(t, err)

	for _, invalid := range []Config{{Contributor: true}, {Contributor: true, ActorID: "client\n"}, {ActorID: "client"}} {
		if err := serve(ctx, root, project.ID, nil, invalid); !errors.Is(err, workspace.ErrInvalid) {
			t.Fatalf("bad configuration %+v: %v", invalid, err)
		}
	}
	config := Config{Contributor: true, ActorID: "client"}
	if err := serve(ctx, t.TempDir(), project.ID, nil, config); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("contributor must not initialize a missing workspace: %v", err)
	}

	server, client := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, root, project.ID, server, config) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, client, nil)
	must(t, err)
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	must(t, err)
	want := map[string]bool{"list_dockets": true, "show_docket": true, "get_docket_context": true, saveNoteTool: false}
	for _, tool := range list.Tools {
		readOnly, ok := want[tool.Name]
		if !ok || tool.Annotations == nil || tool.Annotations.ReadOnlyHint != readOnly {
			t.Fatalf("unexpected tool or authority: %+v", tool)
		}
		delete(want, tool.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing tools: %v", want)
	}

	call := func(args any) *mcp.CallToolResult {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: saveNoteTool, Arguments: args})
		must(t, err)
		return res
	}
	requireToolError := func(res *mcp.CallToolResult, message string) {
		t.Helper()
		for _, content := range res.Content {
			if text, ok := content.(*mcp.TextContent); res.IsError && ok && strings.Contains(text.Text, message) {
				return
			}
		}
		t.Fatalf("wanted tool error containing %q, got %+v", message, res)
	}
	input := saveNoteInput{DocketID: foreign.ID, Body: "note", IdempotencyKey: "request-1"}
	denied := call(input)
	input.DocketID = strings.Repeat("0", 32)
	absent := call(input)
	requireToolError(denied, "not found in configured project")
	if !reflect.DeepEqual(denied, absent) {
		t.Fatal("foreign Docket was distinguishable from a missing one")
	}
	input.DocketID = docket.ID
	oversize := input
	oversize.Body = strings.Repeat("x", workspace.MaxContributionNoteBytes+1)
	requireToolError(call(oversize), "up to 8192 bytes")
	for _, extra := range []string{"actor_id", "project_id", "kind", "path", "approved"} {
		requireToolError(call(map[string]any{
			"docket_id": docket.ID, "body": "note", "expected_revision": 0, "idempotency_key": "request-1", extra: "override",
		}), "")
	}
	requireToolError(call(map[string]any{"docket_id": docket.ID, "body": "note", "idempotency_key": "request-1"}), "expected_revision")
	var saved workspace.NoteContributionResult
	decode(t, call(input), &saved)
	if saved.DocketID != docket.ID || saved.Revision != 1 || saved.Replayed {
		t.Fatalf("unexpected save result: %+v", saved)
	}
	var replay workspace.NoteContributionResult
	decode(t, call(input), &replay)
	if replay.DocketID != docket.ID || replay.Revision != 1 || !replay.Replayed {
		t.Fatalf("unexpected replay result: %+v", replay)
	}
	input.Body = "modified"
	requireToolError(call(input), "idempotency key already used")
	input.IdempotencyKey = "request-2"
	requireToolError(call(input), "document revision conflict")
	if _, err := store.ReadDocument(ctx, foreign.ID, "note"); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("foreign note was created: %v", err)
	}
	must(t, session.Close())
	select {
	case err := <-done:
		must(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
