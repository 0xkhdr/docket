package workspace

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEvidencePersistsWithoutSigningOffRequirement(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	r, err := s.CreateRequirement(ctx, id, "Checkout works", "Run a manual checkout.", RecordSource{})
	mustRecord(t, err)
	input := EvidenceInput{
		Source: "manual: tester", Revision: strings.Repeat("AB", 20), Details: "Observed in local checkout.",
	}
	var want []Evidence
	for _, outcome := range []EvidenceOutcome{EvidenceNotRun, EvidenceUnknown, EvidenceFailed, EvidencePassed} {
		input.Outcome = outcome
		if outcome == EvidencePassed {
			input.RequirementID, input.ExpectedRequirementVersion = r.ID, r.Version
			input.Revision = strings.Repeat("AB", 32)
		}
		got, err := s.RecordEvidence(ctx, id, input)
		mustRecord(t, err)
		if len(got.ID) != 32 || got.DocketID != id || got.Source != input.Source || got.Outcome != outcome ||
			got.Revision != strings.ToLower(input.Revision) || got.Details != input.Details ||
			got.RequirementID != input.RequirementID || got.RequirementVersion != input.ExpectedRequirementVersion {
			t.Fatalf("unexpected evidence: %+v", got)
		}
		_, err = time.Parse(time.RFC3339Nano, got.ObservedAt)
		mustRecord(t, err)
		want = append(want, got)
	}
	unchanged, err := s.GetRequirement(ctx, id, r.ID)
	mustRecord(t, err)
	if unchanged != r {
		t.Fatalf("recording evidence changed requirement: %+v -> %+v", r, unchanged)
	}
	_, err = s.SetRequirementStatus(ctx, id, r.ID, r.Version, RequirementInProgress)
	mustRecord(t, err)

	reopened, err := OpenReadOnly(ctx, root)
	mustRecord(t, err)
	t.Cleanup(func() { reopened.Close() })
	got, err := reopened.ListEvidence(ctx, id)
	mustRecord(t, err)
	if !slices.Equal(got, want) {
		t.Fatalf("reopened evidence = %+v, want %+v", got, want)
	}
	events, err := reopened.Activity(ctx, id)
	mustRecord(t, err)
	var recorded []string
	for _, event := range events {
		if event.Action == "evidence.record" {
			if len(recorded) >= len(want) {
				t.Fatalf("unexpected extra evidence event: %+v", event)
			}
			e := want[len(want)-1-len(recorded)]
			if event.Target != e.ID || event.OccurredAt != e.ObservedAt {
				t.Fatalf("activity %+v does not match evidence %+v", event, e)
			}
			recorded = append(recorded, event.Target)
		}
	}
	if len(recorded) != len(want) {
		t.Fatalf("expected one event per observation; got %+v", recorded)
	}
	for _, query := range []string{`UPDATE evidence SET details = '' WHERE id = ?`, `DELETE FROM evidence WHERE id = ?`} {
		if _, err := s.db.ExecContext(ctx, query, want[0].ID); err == nil {
			t.Fatalf("immutable evidence accepted %s", query)
		}
	}
}

func TestEvidenceRejectsInvalidScopedAndStaleWrites(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	d, err := s.Show(ctx, id)
	mustRecord(t, err)
	other, err := s.Create(ctx, d.ProjectID, "Other Docket")
	mustRecord(t, err)
	r, err := s.CreateRequirement(ctx, id, "Requirement", "Expected behavior.", RecordSource{})
	mustRecord(t, err)
	original := r.Version
	r, err = s.SetRequirementStatus(ctx, id, r.ID, r.Version, RequirementInProgress)
	mustRecord(t, err)
	base := EvidenceInput{Source: "tester", Outcome: EvidencePassed, Revision: strings.Repeat("ab", 20)}
	for _, change := range []func(*EvidenceInput){
		func(i *EvidenceInput) { i.Source = " " },
		func(i *EvidenceInput) { i.Outcome = "" },
		func(i *EvidenceInput) { i.Outcome = "success" },
		func(i *EvidenceInput) { i.Revision = "HEAD" },
		func(i *EvidenceInput) { i.Revision = strings.Repeat("z", 40) },
		func(i *EvidenceInput) { i.RequirementID = r.ID },
		func(i *EvidenceInput) { i.ExpectedRequirementVersion = r.Version },
	} {
		input := base
		change(&input)
		_, err := s.RecordEvidence(ctx, id, input)
		wantRecordError(t, ErrInvalid, err)
	}
	_, err = s.RecordEvidence(ctx, "missing", base)
	wantRecordError(t, ErrNotFound, err)
	_, err = s.ListEvidence(ctx, "missing")
	wantRecordError(t, ErrNotFound, err)
	linked := base
	linked.RequirementID, linked.ExpectedRequirementVersion = r.ID, r.Version
	_, err = s.RecordEvidence(ctx, other.ID, linked)
	wantRecordError(t, ErrNotFound, err)
	linked.ExpectedRequirementVersion = original
	_, err = s.RecordEvidence(ctx, id, linked)
	wantRecordError(t, ErrRecordConflict, err)

	// Fail after the activity insert to prove it rolls back with the observation.
	_, err = s.db.ExecContext(ctx, `CREATE TRIGGER reject_evidence BEFORE INSERT ON evidence
BEGIN SELECT RAISE(ABORT, 'test recording failure'); END`)
	mustRecord(t, err)
	if _, err := s.RecordEvidence(ctx, id, base); err == nil {
		t.Fatal("record unexpectedly succeeded")
	}
	for _, docketID := range []string{id, other.ID} {
		got, err := s.ListEvidence(ctx, docketID)
		mustRecord(t, err)
		if got == nil || len(got) != 0 {
			t.Fatalf("expected empty evidence for %s; got %+v", docketID, got)
		}
	}
	var eventCount int
	err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM activity WHERE action = 'evidence.record'`).Scan(&eventCount)
	mustRecord(t, err)
	if eventCount != 0 {
		t.Fatalf("failed writes left %d activity events", eventCount)
	}
}

func TestEvidenceMigrationFromVersionSeven(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	databaseFixture(t, filepath.Join(root, databaseName),
		legacySchema+documentSchema+decisionSchema+recordSchema+gitLinkSchema+jiraImportSchema+contributionSchema+
			fmt.Sprintf(`PRAGMA application_id = %d; PRAGMA user_version = 7;
INSERT INTO projects VALUES ('existing', '/existing');
INSERT INTO dockets VALUES ('local', 'existing', 'Preexisting docket');`, applicationID))
	s, err := Open(ctx, root)
	mustRecord(t, err)
	t.Cleanup(func() { s.Close() })
	_, err = s.RecordEvidence(ctx, "local", EvidenceInput{
		Source: "tester", Revision: strings.Repeat("a", 40), Outcome: EvidenceUnknown,
	})
	mustRecord(t, err)
	got, err := s.ListEvidence(ctx, "local")
	mustRecord(t, err)
	if len(got) != 1 {
		t.Fatalf("migrated evidence = %+v", got)
	}
}
