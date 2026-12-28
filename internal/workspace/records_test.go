package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestRecordsScopeProvenanceAndPlanOrder(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	d, err := s.Show(ctx, id)
	mustRecord(t, err)
	other, err := s.Create(ctx, d.ProjectID, "Other work")
	mustRecord(t, err)
	_, err = s.SaveDocument(ctx, id, "spec", 0, "# Scope")
	mustRecord(t, err)

	source := RecordSource{Actor: "reviewer", Kind: "document", DocumentKind: "spec", DocumentRevision: 1, Anchor: "#scope"}
	_, err = s.CreateRequirement(ctx, other.ID, "Wrong scope", "Body", source)
	wantRecordError(t, ErrNotFound, err)
	_, err = s.CreateFinding(ctx, "missing", "Unknown docket", "Body", RecordSource{})
	wantRecordError(t, ErrNotFound, err)
	_, err = s.CreateFinding(ctx, id, "Bad body", "a\x00b", RecordSource{})
	wantRecordError(t, ErrInvalid, err)

	r, err := s.CreateRequirement(ctx, id, "Track scope", "**Original**", source)
	mustRecord(t, err)
	f, err := s.CreateFinding(ctx, id, "Observed behavior", "A finding, not verification.", source)
	mustRecord(t, err)
	_, err = s.SaveDocument(ctx, id, "spec", 1, "# Updated")
	mustRecord(t, err)
	got, err := s.GetRequirement(ctx, id, r.ID)
	mustRecord(t, err)
	if got != r || got.Source != source || r.Status != RequirementPending || r.Version != 1 {
		t.Fatalf("requirement = %+v, created %+v", got, r)
	}
	_, err = s.GetFinding(ctx, other.ID, f.ID)
	wantRecordError(t, ErrNotFound, err)
	_, err = s.SetRequirementStatus(ctx, other.ID, r.ID, 1, RequirementAddressed)
	wantRecordError(t, ErrNotFound, err)
	_, err = s.ListQuestions(ctx, "missing")
	wantRecordError(t, ErrNotFound, err)
	findings, err := s.ListFindings(ctx, other.ID)
	mustRecord(t, err)
	if len(findings) != 0 {
		t.Fatalf("cross-Docket findings: %+v", findings)
	}
	findings, err = s.ListFindings(ctx, id)
	mustRecord(t, err)
	if !slices.Equal(findings, []Finding{f}) {
		t.Fatalf("findings = %+v, want %+v", findings, f)
	}

	first, err := s.CreatePlanStep(ctx, id, "First", "", RecordSource{})
	mustRecord(t, err)
	otherFirst, err := s.CreatePlanStep(ctx, other.ID, "Other first", "Notes", RecordSource{})
	mustRecord(t, err)
	second, err := s.CreatePlanStep(ctx, id, "Second", "Notes", RecordSource{})
	mustRecord(t, err)
	first, err = s.SetPlanStepStatus(ctx, id, first.ID, first.Version, PlanStepBlocked)
	mustRecord(t, err)
	second, err = s.SetPlanStepStatus(ctx, id, second.ID, second.Version, PlanStepDone)
	mustRecord(t, err)
	_, err = s.SetPlanStepStatus(ctx, id, second.ID, second.Version, PlanStepBlocked)
	wantRecordError(t, ErrInvalidTransition, err)
	steps, err := s.ListPlanSteps(ctx, id)
	mustRecord(t, err)
	if first.Position != 1 || second.Position != 2 || otherFirst.Position != 1 ||
		!slices.Equal(steps, []PlanStep{first, second}) {
		t.Fatalf("incorrect Docket order: %+v (other: %+v)", steps, otherFirst)
	}
	got, err = s.GetRequirement(ctx, id, r.ID)
	mustRecord(t, err)
	if got != r {
		t.Fatalf("plan/finding mutated requirement: %+v", got)
	}
}

func TestRecordLifecycleAndAudit(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	r, err := s.CreateRequirement(ctx, id, "Requirement", "Body", RecordSource{})
	mustRecord(t, err)
	_, err = s.SetRequirementStatus(ctx, id, r.ID, 0, RequirementAddressed)
	wantRecordError(t, ErrInvalid, err)
	_, err = s.SetRequirementStatus(ctx, id, r.ID, r.Version, RequirementVerified)
	wantRecordError(t, ErrInvalidTransition, err)
	_, err = s.SetRequirementStatus(ctx, id, r.ID, r.Version, "fiction")
	wantRecordError(t, ErrInvalid, err)
	r, err = s.SetRequirementStatus(ctx, id, r.ID, r.Version, RequirementAddressed)
	mustRecord(t, err)
	_, err = s.SetRequirementStatus(ctx, id, r.ID, 1, RequirementInProgress)
	wantRecordError(t, ErrRecordConflict, err)
	r, err = s.SetRequirementStatus(ctx, id, r.ID, r.Version, RequirementVerified)
	mustRecord(t, err)
	if r.Version != 3 || r.Status != RequirementVerified {
		t.Fatalf("requirement = %+v", r)
	}
	q, err := s.CreateQuestion(ctx, id, "What next?", RecordSource{})
	mustRecord(t, err)
	_, err = s.SetQuestionStatus(ctx, id, q.ID, q.Version, QuestionAnswered)
	wantRecordError(t, ErrInvalidTransition, err)
	q, err = s.SetQuestionStatus(ctx, id, q.ID, q.Version, QuestionDeferred)
	mustRecord(t, err)
	_, err = s.AnswerQuestion(ctx, id, q.ID, q.Version, " ", "reviewer")
	wantRecordError(t, ErrInvalid, err)
	q, err = s.AnswerQuestion(ctx, id, q.ID, q.Version, "**Proceed**", " reviewer ")
	mustRecord(t, err)
	if q.Status != QuestionAnswered || q.Answer != "**Proceed**" || q.AnsweredBy != "reviewer" || q.AnsweredAt == "" || q.Version != 3 {
		t.Fatalf("answered question = %+v", q)
	}
	_, err = s.AnswerQuestion(ctx, id, q.ID, q.Version, "New answer", "reviewer")
	wantRecordError(t, ErrInvalidTransition, err)
	q, err = s.SetQuestionStatus(ctx, id, q.ID, q.Version, QuestionResolved)
	mustRecord(t, err)
	if q.Answer != "**Proceed**" || q.Status != QuestionResolved {
		t.Fatalf("resolved question = %+v", q)
	}
	q, err = s.SetQuestionStatus(ctx, id, q.ID, q.Version, QuestionOpen)
	mustRecord(t, err)
	if q.Answer != "" || q.AnsweredBy != "" || q.AnsweredAt != "" || q.Status != QuestionOpen {
		t.Fatalf("reopened question = %+v", q)
	}
	q, err = s.AnswerQuestion(ctx, id, q.ID, q.Version, "Try again.", "second reviewer")
	mustRecord(t, err)
	var count int
	mustRecord(t, s.db.QueryRowContext(ctx, `SELECT count(*) FROM question_answers WHERE question_id = ?`, q.ID).Scan(&count))
	if count != 2 || q.Answer != "Try again." || q.Version != 6 {
		t.Fatalf("answer history count %d, current %+v", count, q)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT action FROM activity WHERE target IN (?, ?) ORDER BY sequence`, r.ID, q.ID)
	mustRecord(t, err)
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action string
		mustRecord(t, rows.Scan(&action))
		actions = append(actions, action)
	}
	mustRecord(t, rows.Err())
	want := []string{"requirement.create", "requirement.status", "requirement.status", "question.create",
		"question.status", "question.answer", "question.status", "question.status", "question.answer"}
	if !slices.Equal(actions, want) {
		t.Fatalf("activity = %v, want %v", actions, want)
	}
}

func TestRecordAuditRollbackAndRecovery(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	q, err := s.CreateQuestion(ctx, id, "What next?", RecordSource{})
	mustRecord(t, err)
	_, err = s.db.ExecContext(ctx, `CREATE TRIGGER reject_record_activity BEFORE INSERT ON activity
WHEN NEW.action IN ('question.answer', 'finding.create')
BEGIN SELECT RAISE(ABORT, 'injected audit failure'); END`)
	mustRecord(t, err)
	_, err = s.AnswerQuestion(ctx, id, q.ID, q.Version, "Recover this answer.", "reviewer")
	if err == nil || !strings.Contains(err.Error(), "injected audit failure") {
		t.Fatalf("answer error = %v", err)
	}
	_, err = s.CreateFinding(ctx, id, "Finding", "Recover this finding.", RecordSource{})
	if err == nil || !strings.Contains(err.Error(), "injected audit failure") {
		t.Fatalf("finding error = %v", err)
	}
	got, err := s.GetQuestion(ctx, id, q.ID)
	mustRecord(t, err)
	fs, err := s.ListFindings(ctx, id)
	mustRecord(t, err)
	if got != q || len(fs) != 0 {
		t.Fatalf("audit rollback failed; question = %+v, findings = %+v", got, fs)
	}
	paths, err := s.RecoverableDocumentPaths(ctx)
	mustRecord(t, err)
	var bodies []string
	for _, path := range paths {
		body, err := os.ReadFile(filepath.Join(root, path))
		mustRecord(t, err)
		bodies = append(bodies, string(body))
	}
	slices.Sort(bodies)
	if !slices.Equal(bodies, []string{"Recover this answer.", "Recover this finding."}) {
		t.Fatalf("recoverable bodies = %v", bodies)
	}
}

func TestRecordBackupAndPublicDocumentBoundary(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	q, err := s.CreateQuestion(ctx, id, "*Question*", RecordSource{})
	mustRecord(t, err)
	q, err = s.AnswerQuestion(ctx, id, q.ID, q.Version, "*Answer*", "local")
	mustRecord(t, err)
	_, err = s.SaveDocument(ctx, id, "question-"+q.ID, 1, "overwrite")
	wantRecordError(t, ErrInvalid, err)
	_, err = s.ReadDocument(ctx, id, "answer-"+q.ID)
	wantRecordError(t, ErrInvalid, err)
	base := t.TempDir()
	backup, restored := filepath.Join(base, "backup"), filepath.Join(base, "restored")
	mustRecord(t, s.Backup(ctx, backup))
	mustRecord(t, Restore(ctx, backup, restored))
	restoredStore := openDocumentStore(t, restored)
	got, err := restoredStore.GetQuestion(ctx, id, q.ID)
	mustRecord(t, err)
	if got != q {
		t.Fatalf("restored question = %+v, want %+v", got, q)
	}
}

func TestRecordMigrationOfV3Snapshot(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	databaseFixture(t, filepath.Join(root, databaseName), legacySchema+documentSchema+decisionSchema+fmt.Sprintf(`
PRAGMA application_id = %d;
PRAGMA user_version = 3;
INSERT INTO projects VALUES ('p', '/project');
INSERT INTO dockets VALUES ('d', 'p', 'Existing docket');
`, applicationID))
	v3, err := openDatabase(root, "rw")
	mustRecord(t, err)
	defer v3.Close()
	before, err := v3.SaveDocument(ctx, "d", "spec", 0, "# Existing body")
	mustRecord(t, err)

	base := t.TempDir()
	backup, restored := filepath.Join(base, "backup"), filepath.Join(base, "restored")
	mustRecord(t, v3.Backup(ctx, backup))
	mustRecord(t, Restore(ctx, backup, restored))
	reader, err := OpenReadOnly(ctx, restored)
	if err == nil {
		reader.Close()
		t.Fatal("read-only open accepted a workspace that requires migration")
	}
	if !strings.Contains(err.Error(), "requires migration") {
		t.Fatal(err)
	}
	migrated := openDocumentStore(t, restored)
	got, err := migrated.ReadDocument(ctx, "d", "spec")
	mustRecord(t, err)
	if got != before {
		t.Fatalf("migrated spec = %+v, want %+v", got, before)
	}
	_, err = migrated.CreateRequirement(ctx, "d", "Keep the scope", "Original v3 specification", RecordSource{
		Kind: "document", DocumentKind: "spec", DocumentRevision: before.Revision,
	})
	mustRecord(t, err)
}

func TestRecordConcurrentWriters(t *testing.T) {
	root, s, id := documentFixture(t)
	other := openDocumentStore(t, root)
	ctx := t.Context()
	p, err := s.CreatePlanStep(ctx, id, "Concurrent status", "", RecordSource{})
	mustRecord(t, err)
	var writers sync.WaitGroup
	results := make(chan error, 2)
	for i, store := range []*Store{s, other} {
		writers.Go(func() {
			_, err := store.SetPlanStepStatus(ctx, id, p.ID, p.Version, []PlanStepStatus{PlanStepBlocked, PlanStepInProgress}[i])
			results <- err
		})
	}
	writers.Wait()
	close(results)
	var successes, conflicts int
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrRecordConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes %d, conflicts %d", successes, conflicts)
	}
}

func mustRecord(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantRecordError(t *testing.T, want, got error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}
