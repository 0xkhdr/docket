package workspace

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func newDecisionWorkspace(t *testing.T) (*Store, Docket) {
	t.Helper()
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p, err := s.AddProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, p.ID, "Decisions")
	if err != nil {
		t.Fatal(err)
	}
	return s, d
}

func TestDecisionLifecycle(t *testing.T) {
	ctx := t.Context()
	s, docket := newDecisionWorkspace(t)
	authority := LocalHumanAuthority{Actor: " maintainer "}
	proposed, err := s.ProposeDecision(ctx, docket.ID, "Keep café support", "Compatibility")
	if err != nil || proposed.Status != DecisionProposed || proposed.Revision != 1 || proposed.Version != 1 ||
		proposed.AcceptedRevision != 0 || proposed.AcceptedBy != "" {
		t.Fatalf("proposal = %+v, %v", proposed, err)
	}
	if _, err := s.AcceptDecision(ctx, proposed.ID, 1, LocalHumanAuthority{}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("unauthorized accept: %v", err)
	}
	other, err := Open(ctx, s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	revised, err := other.ReviseDecision(ctx, proposed.ID, proposed.Version, "Keep café support through v2", "Allow migration")
	if err != nil || revised.Status != DecisionProposed || revised.Revision != 2 || revised.Version != 2 {
		t.Fatalf("revision = %+v, %v", revised, err)
	}
	if _, err := s.ReviseDecision(ctx, proposed.ID, 1, "Stale", "Stale"); !errors.Is(err, ErrDecisionConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	if _, err := s.AcceptDecision(ctx, proposed.ID, 1, authority); !errors.Is(err, ErrDecisionConflict) {
		t.Fatalf("stale acceptance: %v", err)
	}
	accepted, err := s.AcceptDecision(ctx, revised.ID, revised.Version, authority)
	if err != nil || accepted.Status != DecisionAccepted || accepted.AcceptedBy != "maintainer" ||
		accepted.AcceptedRevision != 2 || accepted.Revision != 2 || accepted.Version != 3 ||
		accepted.Text != revised.Text || accepted.Rationale != revised.Rationale {
		t.Fatalf("acceptance = %+v, %v", accepted, err)
	}
	if _, err := s.ReviseDecision(ctx, accepted.ID, accepted.Version, "Rewrite", "Rewrite"); !errors.Is(err, ErrDecisionAccepted) {
		t.Fatalf("revise accepted decision: %v", err)
	}
	if _, err := s.AcceptDecision(ctx, accepted.ID, accepted.Version, LocalHumanAuthority{Actor: "someone else"}); !errors.Is(err, ErrDecisionAccepted) {
		t.Fatalf("reaccept decision: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE decision_revisions SET text = 'Rewrite' WHERE decision_id = ?`, accepted.ID); err == nil {
		t.Fatal("database allowed rewriting revision text")
	}
	var original string
	if err := s.db.QueryRowContext(ctx, `SELECT text FROM decision_revisions WHERE decision_id = ? AND revision = 1`,
		accepted.ID).Scan(&original); err != nil || original != proposed.Text {
		t.Fatalf("original revision = %q, %v", original, err)
	}
	reader, err := OpenReadOnly(ctx, s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if got, err := reader.GetDecision(ctx, accepted.ID); err != nil || got != accepted {
		t.Fatalf("read acceptance = %+v, %v", got, err)
	}
	if got, err := reader.ListDecisions(ctx, docket.ID); err != nil || len(got) != 1 || got[0] != accepted {
		t.Fatalf("list = %+v, %v", got, err)
	}
	var actions string
	if err := s.db.QueryRowContext(ctx, `SELECT group_concat(action, ',') FROM
(SELECT action FROM activity WHERE target = ? ORDER BY sequence)`, accepted.ID).Scan(&actions); err != nil ||
		actions != "decision.propose,decision.revise,decision.accept" {
		t.Fatalf("activity = %q, %v", actions, err)
	}
}

func TestDecisionActivityFailureRollsBackRevisionAndAcceptance(t *testing.T) {
	ctx := t.Context()
	s, docket := newDecisionWorkspace(t)
	d, err := s.ProposeDecision(ctx, docket.ID, "Keep support", "Compatibility")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER reject_decision_activity BEFORE INSERT ON activity
BEGIN SELECT RAISE(ABORT, 'activity failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReviseDecision(ctx, d.ID, d.Version, "Change", "Changed rationale"); err == nil {
		t.Fatal("revision succeeded without activity")
	}
	if _, err := s.AcceptDecision(ctx, d.ID, d.Version, LocalHumanAuthority{Actor: "maintainer"}); err == nil {
		t.Fatal("acceptance succeeded without activity")
	}
	if _, err := s.ProposeDecision(ctx, docket.ID, "Another", "Rationale"); err == nil {
		t.Fatal("proposal succeeded without activity")
	}
	if got, err := s.ListDecisions(ctx, docket.ID); err != nil || len(got) != 1 || got[0] != d {
		t.Fatalf("activity rollback left decisions %+v, %v", got, err)
	}
	var revisions int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM decision_revisions`).Scan(&revisions); err != nil || revisions != 1 {
		t.Fatalf("activity rollback left %d revisions, %v", revisions, err)
	}
}

func TestDecisionMigrationFromV2(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	path := filepath.Join(root, databaseName)
	before := databaseFixture(t, path, legacySchema+documentSchema+fmt.Sprintf(`
PRAGMA application_id = %d;
PRAGMA user_version = 2;
INSERT INTO projects VALUES ('p', '/project');
INSERT INTO dockets VALUES ('d', 'p', 'Existing docket');
INSERT INTO document_revisions VALUES ('d', 'note', 1, 'existing/body.md', zeroblob(32));
INSERT INTO documents VALUES ('d', 'note', 1);
INSERT INTO activity VALUES (1, 'document.note.save', 'd', '2026-01-01T00:00:00Z');
`, applicationID))
	if reader, err := OpenReadOnly(ctx, root); err == nil {
		reader.Close()
		t.Fatal("read-only open accepted v2")
	} else if !strings.Contains(err.Error(), "requires migration") {
		t.Fatal(err)
	}
	assertDatabaseUnchanged(t, path, before)
	s, err := Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var documentPath, action string
	if err := s.db.QueryRowContext(ctx, `SELECT r.path, a.action FROM documents d
JOIN document_revisions r USING (docket_id, kind, revision)
JOIN activity a ON a.target = d.docket_id`).Scan(&documentPath, &action); err != nil ||
		documentPath != "existing/body.md" || action != "document.note.save" {
		t.Fatalf("migration changed existing document/activity: %q %q, %v", documentPath, action, err)
	}
	decision, err := s.ProposeDecision(ctx, "d", "New decision", "Upgrade")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if got, err := reader.GetDecision(ctx, decision.ID); err != nil || got != decision {
		t.Fatalf("read migrated workspace decision = %+v, %v", got, err)
	}
}
