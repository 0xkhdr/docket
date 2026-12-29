package workspace

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func jiraFixture(t *testing.T) (*Store, Project, JiraIssueInput) {
	t.Helper()
	s, err := Open(t.Context(), t.TempDir())
	mustRecord(t, err)
	t.Cleanup(func() { s.Close() })
	p, err := s.AddProject(t.Context(), t.TempDir())
	mustRecord(t, err)
	return s, p, JiraIssueInput{
		Instance: "https://jira.example", IssueID: "123", Key: "OPS-17",
		Title: "Original title", Status: "Open",
		DescriptionADF: json.RawMessage(`{"type":"doc","version":1,"content":[]}`),
		UpdatedAt:      time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	}
}

func TestJiraImportDeduplicatesScopedStableIdentity(t *testing.T) {
	s, p, input := jiraFixture(t)
	ctx := t.Context()
	first, created, err := s.ImportJira(ctx, p.ID, input)
	mustRecord(t, err)
	if !created || first.Docket.Title != input.Title || first.Latest.Revision != 1 || first.ReviewNeeded {
		t.Fatalf("initial import: %+v, created %v", first, created)
	}
	duplicate := input
	duplicate.Key = "MOVED-12"
	duplicate.Instance = "https://JIRA.example:443/"
	duplicate.UpdatedAt = input.UpdatedAt.Add(time.Hour)
	got, created, err := s.ImportJira(ctx, p.ID, duplicate)
	mustRecord(t, err)
	if created || !reflect.DeepEqual(first, got) {
		t.Fatalf("duplicate modified source: %+v, created %v", got, created)
	}
	other, err := s.AddProject(ctx, t.TempDir())
	mustRecord(t, err)
	duplicate = input
	for _, tc := range []struct {
		project string
		issue   JiraIssueInput
	}{
		{other.ID, input},
		{p.ID, func() JiraIssueInput { i := input; i.Instance = "https://other.example"; return i }()},
		{p.ID, func() JiraIssueInput { i := input; i.IssueID = "124"; return i }()},
	} {
		got, created, err = s.ImportJira(ctx, tc.project, tc.issue)
		mustRecord(t, err)
		if !created || got.Docket.ID == first.Docket.ID {
			t.Fatalf("distinct source deduplicated: %+v", got)
		}
	}
	assertJiraCount(t, s, `SELECT count(*) FROM activity WHERE action = 'jira.import'`, 4)
	_, _, err = s.ImportJira(ctx, "missing", input)
	wantRecordError(t, ErrNotFound, err)
}

func TestJiraRefreshHistoryWatermarkAndLocalKnowledge(t *testing.T) {
	s, p, input := jiraFixture(t)
	ctx := t.Context()
	first, _, err := s.ImportJira(ctx, p.ID, input)
	mustRecord(t, err)
	id := first.Docket.ID
	spec, err := s.SaveDocument(ctx, id, "spec", 0, "Locally authored specification")
	mustRecord(t, err)
	req, err := s.CreateRequirement(ctx, id, "Local fact", "Original body", RecordSource{})
	mustRecord(t, err)

	unchanged := input
	unchanged.DescriptionADF = json.RawMessage(`{ "version": 1, "content":[], "type": "doc" }`)
	unchanged.UpdatedAt = input.UpdatedAt.Add(100 * time.Millisecond)
	got, changed, err := s.RefreshJira(ctx, id, unchanged)
	mustRecord(t, err)
	if changed || got.ReviewNeeded || !reflect.DeepEqual(got.Latest, first.Latest) ||
		!got.LatestSeenUpdatedAt.Equal(unchanged.UpdatedAt) || got.CheckedAt.Before(first.CheckedAt) {
		t.Fatalf("unexpected same-content refresh: %+v", got)
	}
	newIssue := input
	newIssue.Title, newIssue.Status, newIssue.Key = "Remote new title", "Done", "OPS-18"
	newIssue.DescriptionADF = json.RawMessage(`{"type":"doc","version":1,"content":[{"type":"extension"}]}`)
	// An unchanged observation still advances the ordering watermark.
	for _, stale := range []time.Time{input.UpdatedAt.Add(time.Nanosecond), unchanged.UpdatedAt} {
		newIssue.UpdatedAt = stale
		_, _, err := s.RefreshJira(ctx, id, newIssue)
		wantRecordError(t, ErrJiraStale, err)
	}
	newIssue.UpdatedAt = unchanged.UpdatedAt.Add(time.Nanosecond)
	got, changed, err = s.RefreshJira(ctx, id, newIssue)
	mustRecord(t, err)
	if !changed || !got.ReviewNeeded || got.Docket != first.Docket ||
		got.Latest.Revision != 2 || got.Latest.Title != newIssue.Title ||
		got.Latest.Key != newIssue.Key || got.Latest.Status != newIssue.Status {
		t.Fatalf("unexpected changed refresh: %+v, changed %v", got, changed)
	}
	gotSpec, err := s.ReadDocument(ctx, id, "spec")
	mustRecord(t, err)
	gotReq, err := s.GetRequirement(ctx, id, req.ID)
	mustRecord(t, err)
	if gotSpec != spec || gotReq != req {
		t.Fatalf("refresh changed local knowledge: spec %+v, requirement %+v", gotSpec, gotReq)
	}
	got, changed, err = s.RefreshJira(ctx, id, newIssue)
	mustRecord(t, err)
	if changed || !got.ReviewNeeded {
		t.Fatalf("retry cleared review or appended a snapshot: %+v", got)
	}
	ro, err := OpenReadOnly(ctx, s.root)
	mustRecord(t, err)
	defer ro.Close()
	readSource, err := ro.GetJiraSource(ctx, id)
	mustRecord(t, err)
	history, err := ro.ListJiraSnapshots(ctx, id)
	mustRecord(t, err)
	if !reflect.DeepEqual(readSource, got) || !reflect.DeepEqual(history, []JiraSnapshot{first.Latest, got.Latest}) {
		t.Fatalf("unexpected source/history: %+v, %+v", readSource, history)
	}
	assertJiraCount(t, s, `SELECT count(*) FROM activity WHERE action = 'jira.refresh'`, 1)
	for _, query := range []string{`UPDATE jira_snapshots SET title = 'oops'`, `DELETE FROM jira_snapshots`} {
		if _, err := s.db.ExecContext(ctx, query); err == nil {
			t.Fatalf("snapshot mutation unexpectedly succeeded: %s", query)
		}
	}
}

func TestJiraRejectsInvalidInputAndUnknownSource(t *testing.T) {
	s, p, input := jiraFixture(t)
	ctx := t.Context()
	for name, mutate := range map[string]func(*JiraIssueInput){
		"credentials": func(i *JiraIssueInput) { i.Instance = "https://user:pass@jira.example" },
		"query":       func(i *JiraIssueInput) { i.Instance += "?token=secret" },
		"empty ID":    func(i *JiraIssueInput) { i.IssueID = "" },
		"bad key":     func(i *JiraIssueInput) { i.Key = "some whitespace" },
		"bad title":   func(i *JiraIssueInput) { i.Title = "\x00" },
		"bad status":  func(i *JiraIssueInput) { i.Status = " " },
		"bad ADF":     func(i *JiraIssueInput) { i.DescriptionADF = json.RawMessage(`{"type":"paragraph"}`) },
		"broken ADF":  func(i *JiraIssueInput) { i.DescriptionADF = json.RawMessage(`{"type":"doc"`) },
		"bad time":    func(i *JiraIssueInput) { i.UpdatedAt = time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			bad := input
			mutate(&bad)
			_, _, err := s.ImportJira(ctx, p.ID, bad)
			wantRecordError(t, ErrInvalid, err)
		})
	}
	assertJiraCount(t, s, `SELECT count(*) FROM dockets`, 0)
	manual, err := s.Create(ctx, p.ID, "Manual docket")
	mustRecord(t, err)
	_, _, err = s.RefreshJira(ctx, manual.ID, input)
	wantRecordError(t, ErrNotFound, err)
	source, _, err := s.ImportJira(ctx, p.ID, input)
	mustRecord(t, err)
	input.IssueID = "999"
	_, _, err = s.RefreshJira(ctx, source.Docket.ID, input)
	wantRecordError(t, ErrInvalid, err)
	assertJiraCount(t, s, `SELECT count(*) FROM jira_snapshots`, 1)
}

func TestJiraWritesRollBackOnActivityFailure(t *testing.T) {
	s, p, input := jiraFixture(t)
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `CREATE TRIGGER fail_jira_activity BEFORE INSERT ON activity
WHEN NEW.action LIKE 'jira.%'
BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END;`)
	mustRecord(t, err)
	_, _, err = s.ImportJira(ctx, p.ID, input)
	if err == nil || !strings.Contains(err.Error(), "audit unavailable") {
		t.Fatalf("expected injected audit error, got %v", err)
	}
	for _, table := range []string{"dockets", "jira_sources", "jira_snapshots"} {
		assertJiraCount(t, s, `SELECT count(*) FROM `+table, 0)
	}
	_, err = s.db.ExecContext(ctx, `DROP TRIGGER fail_jira_activity;
CREATE TRIGGER fail_jira_refresh BEFORE INSERT ON activity WHEN NEW.action = 'jira.refresh'
BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END;`)
	mustRecord(t, err)
	first, _, err := s.ImportJira(ctx, p.ID, input)
	mustRecord(t, err)
	input.Title = "Changed"
	input.UpdatedAt = input.UpdatedAt.Add(time.Second)
	_, _, err = s.RefreshJira(ctx, first.Docket.ID, input)
	if err == nil || !strings.Contains(err.Error(), "audit unavailable") {
		t.Fatalf("expected injected audit error, got %v", err)
	}
	got, err := s.GetJiraSource(ctx, first.Docket.ID)
	mustRecord(t, err)
	if !reflect.DeepEqual(got, first) {
		t.Fatalf("refresh partially committed: %+v", got)
	}
	assertJiraCount(t, s, `SELECT count(*) FROM jira_snapshots`, 1)
}

func TestJiraMigrationFromVersionFive(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	databaseFixture(t, filepath.Join(root, databaseName),
		legacySchema+documentSchema+decisionSchema+recordSchema+gitLinkSchema+
			fmt.Sprintf(`PRAGMA application_id = %d; PRAGMA user_version = 5;
INSERT INTO projects VALUES ('existing', '/existing');
INSERT INTO dockets VALUES ('local', 'existing', 'Preexisting docket');`, applicationID))
	s, err := Open(ctx, root)
	mustRecord(t, err)
	defer s.Close()
	assertJiraCount(t, s, `PRAGMA user_version`, schemaVersion)
	d, err := s.Show(ctx, "local")
	mustRecord(t, err)
	if d.Title != "Preexisting docket" {
		t.Fatalf("migration changed existing docket: %+v", d)
	}
	_, err = s.GetJiraSource(ctx, d.ID)
	wantRecordError(t, ErrNotFound, err)
}

func assertJiraCount(t *testing.T, s *Store, query string, want int) {
	t.Helper()
	var count int
	mustRecord(t, s.db.QueryRowContext(t.Context(), query).Scan(&count))
	if count != want {
		t.Fatalf("%s: got %d, want %d", query, count, want)
	}
}
