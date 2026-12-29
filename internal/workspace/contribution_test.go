package workspace

import (
	"errors"
	"strings"
	"testing"
)

func TestNoteContributionReplayAndProvenance(t *testing.T) {
	ctx := t.Context()
	root, s, docketID := documentFixture(t)
	d, err := s.Show(ctx, docketID)
	mustRecord(t, err)
	in := NoteContribution{DocketID: docketID, Body: "agent draft", IdempotencyKey: "one"}
	out, err := s.SaveContributedNote(ctx, d.ProjectID, "codex:local", in)
	mustRecord(t, err)
	if out != (NoteContributionResult{DocketID: docketID, Revision: 1}) {
		t.Fatalf("save: %+v", out)
	}
	_, err = s.SaveDocument(ctx, docketID, "note", 1, "human edit")
	mustRecord(t, err)
	mustRecord(t, s.Close())
	s = openDocumentStore(t, root)

	replay, err := s.SaveContributedNote(ctx, d.ProjectID, "codex:local", in)
	mustRecord(t, err)
	if replay != (NoteContributionResult{DocketID: docketID, Revision: 1, Replayed: true}) {
		t.Fatalf("replay after reopen and later edit: %+v", replay)
	}
	current, err := s.ReadDocument(ctx, docketID, "note")
	mustRecord(t, err)
	if current.Revision != 2 || current.Body != "human edit" {
		t.Fatalf("replay changed current note: %+v", current)
	}

	second, err := s.Create(ctx, d.ProjectID, "Another docket")
	mustRecord(t, err)
	for _, changed := range []NoteContribution{
		{DocketID: docketID, Body: in.Body, ExpectedRevision: 2, IdempotencyKey: in.IdempotencyKey},
		{DocketID: second.ID, Body: in.Body, IdempotencyKey: in.IdempotencyKey},
	} {
		if _, err := s.SaveContributedNote(ctx, d.ProjectID, "codex:local", changed); !errors.Is(err, ErrIdempotencyConflict) {
			t.Fatalf("changed request should reject used key: %v", err)
		}
	}

	var project, actor, key, target, action, occurredAt string
	var revision int
	err = s.db.QueryRowContext(ctx, `SELECT project_id, actor_id, idempotency_key, revision, target, action, occurred_at
FROM note_contributions JOIN activity ON sequence = activity_sequence`).
		Scan(&project, &actor, &key, &revision, &target, &action, &occurredAt)
	mustRecord(t, err)
	if project != d.ProjectID || actor != "codex:local" || key != "one" || revision != 1 ||
		target != docketID || action != "contributor.note.save" || occurredAt == "" {
		t.Fatalf("wrong audit provenance: %q %q %q %d %q %q %q", project, actor, key, revision, target, action, occurredAt)
	}
	assertJiraCount(t, s, `SELECT count(*) FROM note_contributions`, 1)
	assertJiraCount(t, s, `SELECT count(*) FROM activity WHERE action = 'contributor.note.save'`, 1)

	in.ExpectedRevision = 2
	otherActor, err := s.SaveContributedNote(ctx, d.ProjectID, "other-client", in)
	mustRecord(t, err)
	if otherActor.Revision != 3 || otherActor.Replayed {
		t.Fatalf("key should be independent for another actor: %+v", otherActor)
	}
}

func TestNoteContributionRollsBackWithAuditOrReceiptFailure(t *testing.T) {
	for _, table := range []string{"activity", "note_contributions"} {
		t.Run(table, func(t *testing.T) {
			ctx := t.Context()
			root, s, docketID := documentFixture(t)
			d, err := s.Show(ctx, docketID)
			mustRecord(t, err)
			_, err = s.db.ExecContext(ctx, `CREATE TEMP TRIGGER reject_contribution BEFORE INSERT ON `+table+`
BEGIN SELECT RAISE(ABORT, 'contribution unavailable'); END`)
			mustRecord(t, err)
			in := NoteContribution{DocketID: docketID, Body: "agent draft", IdempotencyKey: "one"}
			if _, err := s.SaveContributedNote(ctx, d.ProjectID, "codex", in); err == nil || !strings.Contains(err.Error(), "contribution unavailable") {
				t.Fatalf("expected injected error, got %v", err)
			}
			assertJiraCount(t, s, `SELECT count(*) FROM note_contributions`, 0)
			assertJiraCount(t, s, `SELECT count(*) FROM activity WHERE action = 'contributor.note.save'`, 0)
			assertJiraCount(t, s, `SELECT count(*) FROM document_revisions`, 0)
			if _, err := s.ReadDocument(ctx, docketID, "note"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("failed contribution left a current note: %v", err)
			}
			recoverable, err := s.RecoverableDocumentPaths(ctx)
			mustRecord(t, err)
			if len(recoverable) != 1 {
				t.Fatalf("failed publication should be recoverable: %v", recoverable)
			}
			mustRecord(t, s.Close())
			s = openDocumentStore(t, root) // TEMP trigger is gone.
			out, err := s.SaveContributedNote(ctx, d.ProjectID, "codex", in)
			mustRecord(t, err)
			if out.Revision != 1 || out.Replayed {
				t.Fatalf("failed attempt consumed the key or revision: %+v", out)
			}
		})
	}
}
