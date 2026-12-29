package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/0xkhdr/docket/internal/workspace"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func discoverySession(t *testing.T, setup func(context.Context, *workspace.Store, workspace.Project, workspace.Docket)) (context.Context, *mcp.ClientSession, workspace.Docket, workspace.Docket) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	root := t.TempDir()
	store, err := workspace.Open(ctx, root)
	must(t, err)
	t.Cleanup(func() { must(t, store.Close()) })
	project, err := store.AddProject(ctx, t.TempDir())
	must(t, err)
	other, err := store.AddProject(ctx, t.TempDir())
	must(t, err)
	d, err := store.Create(ctx, project.ID, "stored instructions marker")
	must(t, err)
	foreign, err := store.Create(ctx, other.ID, "foreign")
	must(t, err)
	if setup != nil {
		setup(ctx, store, project, d)
	}
	st, ct := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, root, project.ID, st) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "discovery-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	must(t, err)
	t.Cleanup(func() {
		must(t, session.Close())
		select {
		case err := <-done:
			must(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	})
	return ctx, session, d, foreign
}

func TestProjectResourceDiscoveryAndScope(t *testing.T) {
	var imported workspace.JiraSource
	ctx, session, d, foreign := discoverySession(t, func(ctx context.Context, store *workspace.Store, project workspace.Project, d workspace.Docket) {
		_, err := store.SaveDocument(ctx, d.ID, "note", 0, "last work note")
		must(t, err)
		_, err = store.SaveDocument(ctx, d.ID, "spec", 0, strings.Repeat("<", maxDocumentBytes))
		must(t, err)
		_, err = store.AttachGit(ctx, project.ID, d.ID, workspace.GitObservation{Branch: "test-branch", Worktree: project.Path})
		must(t, err)
		_, err = store.ProposeDecision(ctx, d.ID, "use local store", "avoid network")
		must(t, err)
		imported, _, err = store.ImportJira(ctx, project.ID, workspace.JiraIssueInput{
			Instance: "https://jira.example.com", IssueID: "123", Key: "TEST-1",
			Title: "cached task", Status: "Open", UpdatedAt: time.Now(),
			DescriptionADF: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` +
				strings.Repeat("x", maxResourceBytes) + `"}]}]}`),
		})
		must(t, err)
	})
	listed, err := session.ListResources(ctx, nil)
	must(t, err)
	projectURI := "docket://projects/" + d.ProjectID + "/context"
	if len(listed.Resources) != 1 || listed.Resources[0].URI != projectURI {
		t.Fatalf("unexpected resources: %+v", listed.Resources)
	}
	read := func(uri string) (*mcp.ReadResourceResult, error) {
		return session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
	}
	var project struct {
		Project     workspace.Project `json:"project"`
		Permissions map[string]bool   `json:"permissions"`
	}
	decodeResource(t, read, projectURI, &project)
	if project.Project.ID != d.ProjectID || !project.Permissions["read_context"] ||
		project.Permissions["save_note_revision"] || project.Permissions["approve"] || project.Permissions["publish"] {
		t.Fatalf("unexpected project context: %+v", project)
	}
	templates, err := session.ListResourceTemplates(ctx, nil)
	must(t, err)
	want := map[string]string{
		"summary": "", "source-task": "", "requirements": "{?offset}", "specification": "",
		"questions": "{?offset}", "decisions": "{?offset}", "plan": "{?offset}", "git-evidence": "", "verification": "{?offset}",
	}
	for _, template := range templates.ResourceTemplates {
		suffix, ok := want[template.Name]
		if !ok || template.URITemplate != "docket://dockets/{docket_id}/"+template.Name+suffix || template.MIMEType != resourceMIME {
			t.Fatalf("unexpected template: %+v", template)
		}
		delete(want, template.Name)
		for _, id := range []string{foreign.ID, strings.Repeat("0", 32)} {
			uri := docketURIPrefix + id + "/" + template.Name
			result, err := read(uri)
			var rpcErr *jsonrpc.Error
			if result != nil || !errors.As(err, &rpcErr) || !reflect.DeepEqual(rpcErr, mcp.ResourceNotFoundError(uri)) {
				t.Fatalf("read %s: %v, %v", uri, result, err)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing templates: %v", want)
	}
	base := docketURIPrefix + d.ID + "/"
	for _, uri := range []string{
		"docket://projects/" + foreign.ProjectID + "/context",
		base + "summary?offset=0", base + "summary#fragment", base + "questions?offset=-1",
		base + "questions?offset=0&project_id=" + foreign.ProjectID, base + "unknown",
		"docket://dockets/%2e%2e/summary",
	} {
		if result, err := read(uri); err == nil || result != nil {
			t.Fatalf("unexpected read success for %s", uri)
		}
	}
	var summary contextOutput
	decodeResource(t, read, base+"summary", &summary)
	if summary.Docket != d || summary.Note == nil || summary.Note.Body != "last work note" {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	var spec documentPreview
	decodeResource(t, read, base+"specification", &spec)
	if spec.Revision != 1 || !spec.Truncated || len(spec.Body) == 0 || len(spec.Body) >= maxDocumentBytes {
		t.Fatalf("unexpected specification preview: revision=%d bytes=%d truncated=%v", spec.Revision, len(spec.Body), spec.Truncated)
	}
	var git workspace.GitLink
	decodeResource(t, read, base+"git-evidence", &git)
	if git.Branch != "test-branch" || git.DocketID != d.ID {
		t.Fatalf("unexpected Git association: %+v", git)
	}
	var decisions resourcePage
	decodeResource(t, read, base+"decisions", &decisions)
	if len(decisions.Items) != 1 || !strings.Contains(string(decisions.Items[0]), "use local store") {
		t.Fatalf("unexpected decisions: %+v", decisions)
	}
	var source struct {
		workspace.JiraSource
		DescriptionTruncated bool `json:"description_truncated"`
	}
	decodeResource(t, read, docketURIPrefix+imported.Docket.ID+"/source-task", &source)
	if source.Latest.Key != "TEST-1" || source.Latest.Revision != 1 || source.CheckedAt.IsZero() ||
		!source.DescriptionTruncated || string(source.Latest.DescriptionADF) != "null" {
		t.Fatal("expected source metadata and freshness without oversized ADF")
	}
}

func TestResourcePaginationAndOversizedRecord(t *testing.T) {
	var ids []string
	ctx, session, d, _ := discoverySession(t, func(ctx context.Context, store *workspace.Store, _ workspace.Project, d workspace.Docket) {
		for _, size := range []int{pageRecordBytes + 1, pageRecordBytes / 2, pageRecordBytes / 2, pageRecordBytes / 2} {
			e, err := store.RecordEvidence(ctx, d.ID, workspace.EvidenceInput{
				Source: "test report", Outcome: workspace.EvidenceUnknown, Revision: strings.Repeat("a", 40), Details: strings.Repeat("x", size),
			})
			must(t, err)
			if size <= pageRecordBytes {
				ids = append(ids, e.ID)
			}
		}
	})
	read := func(uri string) (*mcp.ReadResourceResult, error) {
		return session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
	}
	seen := map[string]bool{}
	omitted, pages := 0, 0
	for uri := docketURIPrefix + d.ID + "/verification"; uri != ""; {
		var page resourcePage
		decodeResource(t, read, uri, &page)
		pages++
		if len(page.Items) == 0 || pages > 4 {
			t.Fatalf("page did not make progress: %s", uri)
		}
		for _, item := range page.Items {
			var record struct {
				workspace.Evidence
				Omitted string `json:"omitted"`
			}
			must(t, json.Unmarshal(item, &record))
			if record.Omitted != "" {
				omitted++
			} else {
				if seen[record.ID] || record.DocketID != d.ID {
					t.Fatalf("duplicate or improperly scoped evidence: %s", record.ID)
				}
				seen[record.ID] = true
			}
		}
		uri = page.NextURI
	}
	if pages < 2 || omitted != 1 || len(seen) != len(ids) {
		t.Fatalf("unexpected pagination: pages=%d omitted=%d ids=%v", pages, omitted, seen)
	}
	for _, id := range ids {
		if !seen[id] {
			t.Errorf("missing evidence %s", id)
		}
	}
}

func TestWorkflowPromptDiscoveryAndScope(t *testing.T) {
	ctx, session, d, foreign := discoverySession(t, nil)
	listed, err := session.ListPrompts(ctx, nil)
	must(t, err)
	want := map[string]string{
		"investigate": "/source-task", "design": "/decisions", "implement": "/plan",
		"review": "/verification", "resume": "/questions", "deliver": "/verification",
	}
	for _, prompt := range listed.Prompts {
		section, ok := want[prompt.Name]
		if !ok || len(prompt.Arguments) != 1 || prompt.Arguments[0].Name != "docket_id" || !prompt.Arguments[0].Required {
			t.Fatalf("unexpected prompt: %+v", prompt)
		}
		delete(want, prompt.Name)
		get := func(args map[string]string) (*mcp.GetPromptResult, error) {
			return session.GetPrompt(ctx, &mcp.GetPromptParams{Name: prompt.Name, Arguments: args})
		}
		result, err := get(map[string]string{"docket_id": d.ID})
		must(t, err)
		if len(result.Messages) != 1 || result.Messages[0].Role != "user" {
			t.Fatalf("unexpected prompt messages: %+v", result)
		}
		text, ok := result.Messages[0].Content.(*mcp.TextContent)
		if !ok || len(text.Text) > 2048 || !strings.Contains(text.Text, docketURIPrefix+d.ID+section) ||
			!strings.Contains(text.Text, "grants no authority") || strings.Contains(text.Text, d.Title) {
			t.Fatalf("unexpected prompt text: %+v", text)
		}
		denied, deniedErr := get(map[string]string{"docket_id": foreign.ID})
		absent, absentErr := get(map[string]string{"docket_id": strings.Repeat("0", 32)})
		if denied != nil || absent != nil || deniedErr == nil || !reflect.DeepEqual(deniedErr, absentErr) {
			t.Fatalf("%s distinguishes foreign from missing: %v vs %v", prompt.Name, deniedErr, absentErr)
		}
		for _, args := range []map[string]string{
			nil, {"docket_id": "../outside"}, {"docket_id": d.ID, "project_id": foreign.ProjectID},
		} {
			if result, err := get(args); result != nil || err == nil {
				t.Fatalf("%s accepted invalid arguments: %v", prompt.Name, args)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing workflows: %v", want)
	}
}

func decodeResource(t *testing.T, read func(string) (*mcp.ReadResourceResult, error), uri string, out any) {
	t.Helper()
	result, err := read(uri)
	must(t, err)
	if len(result.Contents) != 1 || result.Contents[0].URI != uri || result.Contents[0].MIMEType != resourceMIME ||
		len(result.Contents[0].Text) > maxResourceBytes {
		t.Fatalf("unexpected resource result for %s", uri)
	}
	must(t, json.Unmarshal([]byte(result.Contents[0].Text), out))
}
