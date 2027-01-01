package workspace

import (
	"context"
	"errors"
	"testing"

	"github.com/0xkhdr/docket/internal/jira"
)

type jiraFixture func(string) (jira.Issue, error)

func (f jiraFixture) Read(_ context.Context, ref string) (jira.Issue, error) { return f(ref) }

func TestJiraImportRefreshAndStale(t *testing.T) {
	ctx := t.Context()
	s := mustOpen(t, t.TempDir())
	project, err := s.CreateProject(ctx, "Fixture project")
	require(t, project, err)
	title := "Initial remote title"
	issue := jira.Issue{SiteURL: "https://fixture.atlassian.net", SourceID: "123", Key: "APP-1", Title: &title}
	fetch := jiraFixture(func(ref string) (jira.Issue, error) {
		if ref != "APP-1" && ref != "123" {
			t.Fatalf("unexpected ref: %s", ref)
		}
		return issue, nil
	})
	imported, err := s.ImportJira(ctx, project.ID, "APP-1", fetch)
	require(t, imported, err)
	duplicate, err := s.ImportJira(ctx, project.ID, "123", fetch)
	if require(t, duplicate, err).TaskID != imported.TaskID || duplicate.Revision != 1 {
		t.Fatalf("unexpected duplicate: %+v", duplicate)
	}
	task, err := s.ReadTask(ctx, imported.TaskID)
	require(t, task, err)
	note, err := s.SaveDocument(ctx, imported.TaskID, Note, 0, "Local notes")
	require(t, note, err)
	title = "Changed remote title"
	issue.Key = "APP-2"
	updated, err := s.RefreshJira(ctx, imported.TaskID, issue.SiteURL, fetch)
	if require(t, updated, err).Revision != 2 || updated.Issue.Key != "APP-2" || updated.Stale {
		t.Fatalf("unexpected refresh: %+v", updated)
	}
	offline := errors.New("fixture transport offline")
	_, err = s.RefreshJira(ctx, imported.TaskID, issue.SiteURL, jiraFixture(func(string) (jira.Issue, error) {
		return jira.Issue{}, offline
	}))
	if !errors.Is(err, offline) {
		t.Fatal(err)
	}
	cached, err := s.ReadJira(ctx, imported.TaskID)
	if !require(t, cached, err).Stale || cached.Revision != 2 {
		t.Fatalf("offline cache: %+v", cached)
	}
	fresh, err := s.RefreshJira(ctx, imported.TaskID, issue.SiteURL, fetch)
	if require(t, fresh, err).Stale || fresh.Revision != 2 {
		t.Fatalf("unchanged refresh: %+v", fresh)
	}
	local, err := s.ReadTask(ctx, imported.TaskID)
	if require(t, local, err).Name != "Initial remote title" {
		t.Fatalf("refresh changed the local task: %+v", local)
	}
	got, err := s.ReadDocument(ctx, imported.TaskID, Note)
	if require(t, got, err) != note {
		t.Fatalf("refresh changed the local note: %+v", got)
	}
}
