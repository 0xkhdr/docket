package workspace

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDiffJiraSnapshotsOffline(t *testing.T) {
	s, p, input := jiraFixture(t)
	ctx := t.Context()
	first, _, err := s.ImportJira(ctx, p.ID, input)
	mustRecord(t, err)
	id := first.Docket.ID
	next := input
	next.Key, next.Title, next.Status = "NEW-17", "New title", "Done"
	next.DescriptionADF = nil
	next.UpdatedAt = input.UpdatedAt.Add(time.Hour)
	_, _, err = s.RefreshJira(ctx, id, next)
	mustRecord(t, err)
	other := input
	other.IssueID = "other"
	second, _, err := s.ImportJira(ctx, p.ID, other)
	mustRecord(t, err)

	diff, err := s.DiffJiraSnapshots(ctx, id, 1, 2)
	mustRecord(t, err)
	raw, err := json.Marshal(diff)
	mustRecord(t, err)
	want := `{"docket_id":"` + id + `","from_revision":1,"to_revision":2,` +
		`"key":{"before":"OPS-17","after":"NEW-17"},` +
		`"title":{"before":"Original title","after":"New title"},` +
		`"status":{"before":"Open","after":"Done"},` +
		`"description_adf":{"before":{"content":[],"type":"doc","version":1},"after":null}}`
	if string(raw) != want {
		t.Fatalf("diff JSON = %s, want %s", raw, want)
	}
	reverse, err := s.DiffJiraSnapshots(ctx, id, 2, 1)
	mustRecord(t, err)
	if reverse.Key.Before != next.Key || reverse.DescriptionADF.Before != nil ||
		!reflect.DeepEqual(reverse.DescriptionADF.After, diff.DescriptionADF.Before) {
		t.Fatalf("reverse diff = %+v", reverse)
	}
	same, err := s.DiffJiraSnapshots(ctx, id, 1, 1)
	mustRecord(t, err)
	if same != (JiraSnapshotDiff{DocketID: id, FromRevision: 1, ToRevision: 1}) {
		t.Fatalf("same revision diff = %+v", same)
	}
	_, err = s.DiffJiraSnapshots(ctx, second.Docket.ID, 1, 2)
	wantRecordError(t, ErrNotFound, err)
	_, err = s.DiffJiraSnapshots(ctx, id, 0, 1)
	wantRecordError(t, ErrInvalid, err)
}

func TestDraftJiraUpdateReadOnly(t *testing.T) {
	s, p, input := jiraFixture(t)
	ctx := t.Context()
	first, _, err := s.ImportJira(ctx, p.ID, input)
	mustRecord(t, err)
	id := first.Docket.ID
	spec, err := s.SaveDocument(ctx, id, "spec", 0, "Local spec must stay local")
	mustRecord(t, err)
	_, err = s.CreateQuestion(ctx, id, "Private question", RecordSource{})
	mustRecord(t, err)
	step, err := s.CreatePlanStep(ctx, id, "Private step", "", RecordSource{})
	mustRecord(t, err)
	_, err = s.SetPlanStepStatus(ctx, id, step.ID, step.Version, PlanStepBlocked)
	mustRecord(t, err)
	before, err := s.Activity(ctx, id)
	mustRecord(t, err)

	ro, err := OpenReadOnly(ctx, s.root)
	mustRecord(t, err)
	defer ro.Close()
	draft, err := ro.DraftJiraUpdate(ctx, id, "  Reviewed the acceptance criteria.\nNext: confirm scope.  ")
	mustRecord(t, err)
	if draft.Key != input.Key || draft.IssueID != input.IssueID || draft.Instance != input.Instance ||
		draft.SnapshotRevision != 1 || draft.DocketID != id || draft.ReviewNeeded {
		t.Fatalf("unexpected target: %+v", draft)
	}
	for _, line := range []string{"Reviewed the acceptance criteria.\nNext: confirm scope.", "Open questions: 1",
		"Blocked plan steps: 1", "Todo or in-progress plan steps: 0", "Requirements addressed or flagged for review: 0"} {
		if !strings.Contains(draft.Body, line) {
			t.Errorf("draft is missing %q: %s", line, draft.Body)
		}
	}
	for _, text := range []string{"Private question", "Private step", spec.Body} {
		if strings.Contains(draft.Body, text) {
			t.Errorf("draft contains locally stored text %q", text)
		}
	}
	again, err := ro.DraftJiraUpdate(ctx, id, "Reviewed the acceptance criteria.\nNext: confirm scope.")
	mustRecord(t, err)
	if again != draft {
		t.Fatalf("draft changed: %+v vs %+v", draft, again)
	}
	_, err = ro.DiffJiraSnapshots(ctx, id, 1, 1)
	mustRecord(t, err)
	_, err = ro.DraftJiraUpdate(ctx, id, " \n\t ")
	wantRecordError(t, ErrInvalid, err)
	_, err = ro.DraftJiraUpdate(ctx, "missing", "Summary")
	wantRecordError(t, ErrNotFound, err)
	after, err := s.Activity(ctx, id)
	mustRecord(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("review operations changed activity")
	}
	afterSpec, err := s.ReadDocument(ctx, id, "spec")
	mustRecord(t, err)
	if afterSpec != spec {
		t.Fatalf("review operations changed spec: %+v", afterSpec)
	}
}
