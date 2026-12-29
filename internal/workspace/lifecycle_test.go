package workspace

import (
	"errors"
	"fmt"
	"testing"
)

func TestDocketLifecycleRoundTrip(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	d, err := s.Show(ctx, id)
	if err != nil || d.Stage != "captured" || d.Version != 1 || d.Archived || d.Blocked || d.Paused {
		t.Fatalf("initial Docket: %+v, %v", d, err)
	}
	if _, err := s.SaveDocument(ctx, id, "note", 0, "Documents original"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDocument(ctx, id, "note", 1, "Documents current"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetDocketStage(ctx, id, 1, "completed", " "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("skip without reason: %v", err)
	}
	d, err = s.SetDocketStage(ctx, id, 1, "investigating", "")
	if err != nil || d.Stage != "investigating" || d.Version != 2 {
		t.Fatalf("forward stage: %+v, %v", d, err)
	}
	d, err = s.SetDocketStage(ctx, id, 2, "captured", "  Recheck scope  ")
	if err != nil || d.Stage != "captured" || d.Version != 3 {
		t.Fatalf("backward stage: %+v, %v", d, err)
	}
	d, err = s.SetDocketFlags(ctx, id, 3, true, true, "Awaiting input")
	if err != nil || !d.Blocked || !d.Paused || d.Stage != "captured" || d.Version != 4 {
		t.Fatalf("set flags: %+v, %v", d, err)
	}
	d, err = s.ArchiveDocket(ctx, id, 4, "Set aside")
	if err != nil || !d.Archived || d.Version != 5 {
		t.Fatalf("archive: %+v, %v", d, err)
	}
	if got, err := s.ArchiveDocket(ctx, id, 5, ""); err != nil || got != d {
		t.Fatalf("repeat archive: %+v, %v", got, err)
	}
	if _, err := s.SetDocketStage(ctx, id, 5, "investigating", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("stage archived Docket: %v", err)
	}
	for _, tc := range []struct {
		name string
		list func() (int, error)
		want int
	}{
		{"active list", func() (int, error) { ds, err := s.ListDockets(ctx, d.ProjectID); return len(ds), err }, 0},
		{"archived list", func() (int, error) { ds, err := s.ListArchivedDockets(ctx, d.ProjectID); return len(ds), err }, 1},
		{"active search", func() (int, error) { ds, err := s.Search(ctx, "Documents"); return len(ds), err }, 0},
		{"archived search", func() (int, error) { ds, err := s.SearchArchived(ctx, "Documents"); return len(ds), err }, 2},
	} {
		if n, err := tc.list(); err != nil || n != tc.want {
			t.Fatalf("%s returned %d, %v; want %d", tc.name, n, err, tc.want)
		}
	}
	other, err := OpenExisting(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if got, err := other.Show(ctx, id); err != nil || got != d {
		t.Fatalf("explicit reopen: %+v, %v", got, err)
	}
	if _, err := other.RestoreDocket(ctx, id, 4, ""); !errors.Is(err, ErrDocketVersionConflict) {
		t.Fatalf("stale restore: %v", err)
	}
	d, err = other.RestoreDocket(ctx, id, 5, "")
	if err != nil || d.Archived || !d.Blocked || !d.Paused || d.Stage != "captured" || d.Version != 6 {
		t.Fatalf("restore: %+v, %v", d, err)
	}
	if got, err := s.Search(ctx, "Documents"); err != nil || len(got) != 2 {
		t.Fatalf("restored search: %+v, %v", got, err)
	}
	assertJiraCount(t, s, `SELECT count(*) FROM document_revisions`, 2)
	assertJiraCount(t, s, `SELECT count(*) FROM docket_lifecycle_history`, 5)
	var audit string
	err = s.db.QueryRowContext(ctx, `SELECT a.action || ':' || h.reason
FROM docket_lifecycle_history h JOIN activity a ON a.sequence = h.activity_sequence
WHERE h.docket_id = ? AND a.target = ? AND h.version = 3`, id, id).Scan(&audit)
	if err != nil || audit != "docket.stage.set:Recheck scope" {
		t.Fatalf("audit: %q, %v", audit, err)
	}
}

func TestDocketLifecycleAuditFailureRollsBack(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER reject_lifecycle BEFORE INSERT ON docket_lifecycle_history
BEGIN SELECT RAISE(ABORT, 'test rejects lifecycle audit'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ArchiveDocket(ctx, id, 1, ""); err == nil {
		t.Fatal("archive with failed audit succeeded")
	}
	if d, err := s.Show(ctx, id); err != nil || d.Archived || d.Version != 1 {
		t.Fatalf("failed audit changed Docket: %+v, %v", d, err)
	}
	assertJiraCount(t, s, `SELECT count(*) FROM activity WHERE action = 'docket.archive'`, 0)
}

func TestDocketLifecycleMigrationPreservesExistingHistory(t *testing.T) {
	root := t.TempDir()
	path := root + "/" + databaseName
	databaseFixture(t, path, legacySchema+documentSchema+decisionSchema+recordSchema+gitLinkSchema+
		jiraImportSchema+contributionSchema+evidenceSchema+fmt.Sprintf(`
PRAGMA application_id = %d; PRAGMA user_version = 8;
INSERT INTO projects VALUES ('p', 'Project');
INSERT INTO dockets VALUES ('d', 'p', 'Existing Docket');
INSERT INTO activity VALUES (1, 'docket.create', 'd', '2026-01-01T00:00:00Z');`, applicationID))
	s, err := Open(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d, err := s.Show(t.Context(), "d")
	if err != nil || d != (Docket{ID: "d", ProjectID: "p", Title: "Existing Docket", Stage: "captured", Version: 1}) {
		t.Fatalf("migrated Docket: %+v, %v", d, err)
	}
	assertJiraCount(t, s, `SELECT count(*) FROM activity WHERE action = 'docket.create'`, 1)
	assertJiraCount(t, s, `SELECT count(*) FROM docket_lifecycle_history`, 0)
}
