package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/0xkhdr/docket/internal/report"
)

// Extend the existing revision store without changing historical paths or keys.
const schemaV4 = `
ALTER TABLE audit RENAME TO audit_v2;
ALTER TABLE revisions RENAME TO revisions_v2;
DROP INDEX audit_create;
DROP INDEX audit_save;
` + revisionTableStart + `'note','spec','mrpr','standup'` + revisionTableEnd + auditSchema + `
INSERT INTO revisions SELECT * FROM revisions_v2;
INSERT INTO audit SELECT * FROM audit_v2;
DROP TABLE audit_v2;
DROP TABLE revisions_v2;
CREATE TABLE report_generations (
  task_id TEXT NOT NULL,
  task_type TEXT GENERATED ALWAYS AS ('docket') VIRTUAL,
  kind TEXT NOT NULL CHECK(kind IN ('mrpr','standup')),
  revision INTEGER NOT NULL,
  provenance TEXT NOT NULL CHECK(json_valid(provenance)),
  PRIMARY KEY(task_id,kind,revision),
  FOREIGN KEY(task_id,task_type) REFERENCES records(id,type),
  FOREIGN KEY(task_id,kind,revision) REFERENCES revisions(owner_id,kind,revision)
) STRICT;
PRAGMA user_version=4;
`

const (
	MRPR    = "mrpr"
	Standup = "standup"
)

func validReportKind(kind string) bool { return kind == MRPR || kind == Standup }

type ReportDraft struct {
	Document
	Provenance ReportProvenance `json:"provenance"`
}

type ReportProvenance struct {
	GeneratedAt        time.Time     `json:"generated_at"`
	GenerationRevision int           `json:"generation_revision"`
	Inputs             []ReportInput `json:"inputs"`
	Window             *ReportWindow `json:"window,omitempty"`
}

type ReportInput struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Revision int    `json:"revision,omitempty"`
}

type ReportWindow struct {
	From     time.Time `json:"from"`
	Until    time.Time `json:"until"`
	Timezone string    `json:"timezone"`
}

type ReportOptions struct {
	EvidenceIDs []string
	Window      report.Window
}

// PreviewReport renders from committed local inputs without saving a draft.
func (s *Store) PreviewReport(ctx context.Context, task, kind string, options ReportOptions) (string, error) {
	body, _, err := s.renderReport(ctx, task, kind, options)
	return body, err
}

// GenerateReport appends a generated revision to the task's draft of this kind.
// Expected=0 creates it; regenerating requires the current revision.
func (s *Store) GenerateReport(ctx context.Context, task, kind string, expected int, options ReportOptions) (ReportDraft, error) {
	body, provenance, err := s.renderReport(ctx, task, kind, options)
	if err != nil {
		return ReportDraft{}, err
	}
	doc, err := s.saveRevision(ctx, task, kind, expected, body, func(c *sql.Conn, n int) error {
		provenance.GeneratedAt = time.Now().UTC()
		provenance.GenerationRevision = n
		data, err := json.Marshal(provenance)
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, `INSERT INTO report_generations(task_id,kind,revision,provenance)
			VALUES(?,?,?,?)`, task, kind, n, string(data))
		return err
	})
	return ReportDraft{Document: doc, Provenance: provenance}, err
}

// SaveReport appends an edit while retaining the originating generation.
func (s *Store) SaveReport(ctx context.Context, task, kind string, expected int, body string) (ReportDraft, error) {
	if !validReportKind(kind) || expected <= 0 {
		return ReportDraft{}, ErrInvalid
	}
	var provenance ReportProvenance
	doc, err := s.saveRevision(ctx, task, kind, expected, body, func(c *sql.Conn, _ int) error {
		var err error
		provenance, err = generation(ctx, c, task, kind, expected)
		return err
	})
	return ReportDraft{Document: doc, Provenance: provenance}, err
}

// ReadReport returns the current (revision=0) or a historical draft.
func (s *Store) ReadReport(ctx context.Context, task, kind string, revision int) (ReportDraft, error) {
	if !validReportKind(kind) {
		return ReportDraft{}, ErrInvalid
	}
	doc, err := s.readRevision(ctx, task, kind, revision)
	if err != nil {
		return ReportDraft{}, err
	}
	p, err := generation(ctx, s.db, task, kind, doc.Revision)
	return ReportDraft{Document: doc, Provenance: p}, err
}

func generation(ctx context.Context, q queryer, task, kind string, n int) (ReportProvenance, error) {
	var p ReportProvenance
	var data string
	var rev int
	err := q.QueryRowContext(ctx, `SELECT revision,provenance FROM report_generations
		WHERE task_id=? AND kind=? AND revision<=? ORDER BY revision DESC LIMIT 1`, task, kind, n).Scan(&rev, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w: missing report generation", ErrIntegrity)
	}
	if err != nil {
		return p, classify(err)
	}
	if err := json.Unmarshal([]byte(data), &p); err != nil || p.GeneratedAt.IsZero() || p.GenerationRevision != rev {
		return p, fmt.Errorf("%w: invalid report provenance", ErrIntegrity)
	}
	return p, nil
}

func (s *Store) renderReport(ctx context.Context, task, kind string, options ReportOptions) (string, ReportProvenance, error) {
	var p ReportProvenance
	if !validReportKind(kind) {
		return "", p, ErrInvalid
	}
	inputs, err := s.Resume(ctx, task)
	if err != nil {
		return "", p, err
	}
	p.Inputs = []ReportInput{{Kind: "task", ID: task}}
	addEvidence := func(id string) {
		p.Inputs = append(p.Inputs, ReportInput{Kind: "manual_evidence", ID: id})
	}
	if kind == Standup {
		window := options.Window
		in := report.StandupInput{Window: window}
		for _, e := range inputs.Evidence {
			if !e.RecordedAt.IsZero() && !e.RecordedAt.Before(window.From) && e.RecordedAt.Before(window.Until) {
				addEvidence(e.ID)
				in.Activity = append(in.Activity, report.Activity{At: e.RecordedAt, Description: "Manual: " + e.Source + " — " + e.Description})
			}
		}
		body, err := report.RenderStandup(in)
		if err != nil {
			return "", p, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		p.Window = &ReportWindow{From: window.From.UTC(), Until: window.Until.UTC(), Timezone: window.Location.String()}
		return body, p, nil
	}
	in := report.DraftInput{Purpose: inputs.Task.Name}
	for _, r := range inputs.Requirements {
		p.Inputs = append(p.Inputs, ReportInput{Kind: "requirement", ID: r.ID, Revision: 1})
		in.Requirements = append(in.Requirements, report.Requirement{ID: r.ID, Revision: "1", Description: r.Description})
	}
	available := make(map[string]ManualEvidence, len(inputs.Evidence))
	for _, e := range inputs.Evidence {
		available[e.ID] = e
	}
	outcomes := map[string]report.Outcome{"passed": report.Passed, "failed": report.Failed, "not-run": report.NotRun, "unknown": report.Unknown}
	for _, id := range options.EvidenceIDs {
		e, ok := available[id]
		if !ok {
			return "", p, fmt.Errorf("%w: unknown or duplicate evidence %q for this task", ErrInvalid, id)
		}
		delete(available, id)
		addEvidence(id)
		in.SelectedEvidence = append(in.SelectedEvidence, report.Evidence{
			ID: e.ID, Source: "Manual: " + e.Source, Description: e.Description,
			Reference: e.Reference, RecordedAt: e.RecordedAt, Outcome: outcomes[e.Outcome],
		})
	}
	return report.RenderMRPR(in), p, nil
}
