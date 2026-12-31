package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	project = "11111111111111111111111111111111"
	local   = "22222222222222222222222222222222"
	foreign = "33333333333333333333333333333333"
	absent  = "44444444444444444444444444444444"
	large   = "55555555555555555555555555555555"
	escaped = "66666666666666666666666666666666"
	failed  = "77777777777777777777777777777777"
)

type fixture struct{}

func (fixture) ReadProject(_ context.Context, scope string) (Project, error) {
	return Project{ID: scope, Name: "Synthetic project"}, nil
}

func (fixture) ReadDocketContext(_ context.Context, scope, id, kind string) (DocketContext, error) {
	if scope != project {
		return DocketContext{}, fmt.Errorf("unexpected scope: %q", scope)
	}
	d := DocketContext{ID: id, ProjectID: scope, Name: "Synthetic Docket"}
	switch id {
	case absent:
		return DocketContext{}, fmt.Errorf("no record %s: %w", id, ErrNotFound)
	case foreign:
		// Simulate a faulty adapter returning a record outside the project.
		d.ProjectID = foreign
		d.Name = "foreign secret"
	case failed:
		return DocketContext{}, fmt.Errorf("failed to read /private/local/path")
	}
	if kind == "note" {
		body := "Synthetic note"
		switch id {
		case large:
			body = strings.Repeat("x", MaxDocumentBytes+1)
		case escaped:
			body = strings.Repeat("<", MaxDocumentBytes)
		}
		d.Document = &Document{Kind: kind, Revision: 3, Body: body}
	}
	return d, nil
}

// The SDK client talks to an actual child stdin/stdout, not an in-memory transport.
func TestStdioHelper(t *testing.T) {
	if os.Getenv("DOCKET_MCP_TEST_HELPER") != "1" {
		return
	}
	if err := ServeStdio(context.Background(), fixture{}, project); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(0)
}

func child(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioHelper$")
	cmd.Env = append(os.Environ(), "DOCKET_MCP_TEST_HELPER=1")
	return cmd
}

func TestScopedStdio(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := child(ctx)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()
	c := sdk.NewClient(&sdk.Implementation{Name: "test-client"}, nil)
	session, err := c.Connect(ctx, &sdk.IOTransport{Reader: output, Writer: input}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	caps := session.InitializeResult().Capabilities
	if caps.Tools == nil || caps.Resources != nil || caps.Prompts != nil {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("tool %q is not marked read-only", tool.Name)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"get_docket_context", "get_project"}) {
		t.Fatalf("unexpected tools: %v", names)
	}
	call := func(tool string, args map[string]any) *sdk.CallToolResult {
		t.Helper()
		r, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	text := func(r *sdk.CallToolResult) string {
		t.Helper()
		if len(r.Content) != 1 {
			t.Fatalf("unexpected content: %+v", r)
		}
		b, ok := r.Content[0].(*sdk.TextContent)
		if !ok {
			t.Fatalf("expected text fallback: %+v", r)
		}
		return b.Text
	}
	p := call("get_project", nil)
	if p.IsError || !strings.Contains(text(p), project) {
		t.Fatalf("unexpected project: %+v", p)
	}
	if r := call("get_project", map[string]any{"project_id": foreign}); !r.IsError {
		t.Fatal("get_project accepted a scope override")
	}
	for _, kind := range []string{"", "note", "spec"} {
		args := map[string]any{"docket_id": local}
		if kind != "" {
			args["document"] = kind
		}
		r := call("get_docket_context", args)
		var got DocketContext
		b, _ := json.Marshal(r.StructuredContent)
		if r.IsError || json.Unmarshal(b, &got) != nil || got.ID != local || got.ProjectID != project {
			t.Fatalf("unexpected Docket: %s", b)
		}
		if kind == "note" {
			if got.Document == nil || got.Document.Revision != 3 || got.Document.Body != "Synthetic note" {
				t.Fatalf("unexpected note: %+v", got.Document)
			}
		} else if got.Document != nil {
			t.Fatalf("unexpected document for %q: %+v", kind, got.Document)
		}
	}
	for id, want := range map[string]string{
		absent: ErrNotFound.Error(), foreign: ErrNotFound.Error(),
		large: ErrTooLarge.Error(), escaped: ErrTooLarge.Error(), failed: errRead.Error(),
	} {
		r := call("get_docket_context", map[string]any{"docket_id": id, "document": "note"})
		if !r.IsError || r.StructuredContent != nil || text(r) != want {
			t.Errorf("%s: expected sanitized %q, got %+v", id, want, r)
		}
	}
	for _, args := range []map[string]any{
		{"docket_id": local, "project_id": foreign},
		{"docket_id": local, "document": "../../secret"},
		{"docket_id": "../" + local},
		{},
	} {
		if r := call("get_docket_context", args); !r.IsError {
			t.Errorf("accepted invalid arguments: %v", args)
		}
	}
}

func TestOversizedStdioFrame(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := child(ctx)
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","padding":"` +
		strings.Repeat("x", maxRequestBytes) + "\"}\n")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil || err == nil || !strings.Contains(string(output), "exceeded the configured maximum line length") {
		t.Fatalf("expected transport frame size rejection; err=%v output=%q", err, output)
	}
}

func TestExplicitScopeRequired(t *testing.T) {
	for _, id := range []string{"", "*", "../project"} {
		if _, err := newServer(fixture{}, id); err == nil {
			t.Errorf("accepted invalid project scope %q", id)
		}
	}
}
