package workspace

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const evidenceSchema = `
CREATE UNIQUE INDEX requirements_by_scope ON requirements(docket_id, id);
CREATE TABLE evidence (
    id TEXT PRIMARY KEY NOT NULL,
    docket_id TEXT NOT NULL REFERENCES dockets(id),
    source TEXT NOT NULL CHECK (length(source) > 0),
    outcome TEXT NOT NULL CHECK (outcome IN ('passed', 'failed', 'not_run', 'unknown')),
    revision TEXT NOT NULL CHECK (length(revision) IN (40, 64) AND revision NOT GLOB '*[^0-9a-f]*'),
    details TEXT NOT NULL,
    requirement_id TEXT,
    requirement_version INTEGER CHECK (requirement_version > 0),
    activity_sequence INTEGER NOT NULL UNIQUE REFERENCES activity(sequence),
    CHECK ((requirement_id IS NULL) = (requirement_version IS NULL)),
    FOREIGN KEY (docket_id, requirement_id) REFERENCES requirements(docket_id, id)
) STRICT;
CREATE INDEX evidence_by_docket ON evidence(docket_id, activity_sequence);
CREATE TRIGGER evidence_no_update BEFORE UPDATE ON evidence
BEGIN SELECT RAISE(ABORT, 'evidence is immutable'); END;
CREATE TRIGGER evidence_no_delete BEFORE DELETE ON evidence
BEGIN SELECT RAISE(ABORT, 'evidence is immutable'); END;
`

type EvidenceOutcome string

const (
	EvidencePassed  EvidenceOutcome = "passed"
	EvidenceFailed  EvidenceOutcome = "failed"
	EvidenceNotRun  EvidenceOutcome = "not_run"
	EvidenceUnknown EvidenceOutcome = "unknown"
)

// EvidenceInput describes a manually reported observation. Source attributes
// the report; it does not authenticate the reporter. Revision is a full Git
// commit ID supplied by the caller, not independently checked by the store.
type EvidenceInput struct {
	Source                     string
	Outcome                    EvidenceOutcome
	Revision                   string
	Details                    string
	RequirementID              string
	ExpectedRequirementVersion int64
}

// Evidence is a recorded observation, not a sign-off or a requirement status.
// The recorded requirement version does not move when the requirement changes.
type Evidence struct {
	ID                 string          `json:"id"`
	DocketID           string          `json:"docket_id"`
	Source             string          `json:"source"`
	Outcome            EvidenceOutcome `json:"outcome"`
	Revision           string          `json:"revision"`
	Details            string          `json:"details,omitempty"`
	RequirementID      string          `json:"requirement_id,omitempty"`
	RequirementVersion int64           `json:"requirement_version,omitempty"`
	ObservedAt         string          `json:"observed_at"`
}

// RecordEvidence appends an observation without changing its linked requirement.
func (s *Store) RecordEvidence(ctx context.Context, docketID string, input EvidenceInput) (Evidence, error) {
	source := strings.TrimSpace(input.Source)
	if source == "" || !utf8.ValidString(source) || strings.ContainsRune(source, 0) {
		return Evidence{}, fmt.Errorf("%w: evidence requires a nonempty UTF-8 source", ErrInvalid)
	}
	switch input.Outcome {
	case EvidencePassed, EvidenceFailed, EvidenceNotRun, EvidenceUnknown:
	default:
		return Evidence{}, fmt.Errorf("%w: evidence outcome must be passed, failed, not_run, or unknown", ErrInvalid)
	}
	_, revisionErr := hex.DecodeString(input.Revision)
	if revisionErr != nil || (len(input.Revision) != 40 && len(input.Revision) != 64) {
		return Evidence{}, fmt.Errorf("%w: evidence revision must be a full Git commit ID", ErrInvalid)
	}
	if !utf8.ValidString(input.Details) || strings.ContainsRune(input.Details, 0) {
		return Evidence{}, fmt.Errorf("%w: evidence details must be valid UTF-8 without NUL", ErrInvalid)
	}
	if (input.RequirementID == "" && input.ExpectedRequirementVersion != 0) ||
		(input.RequirementID != "" && input.ExpectedRequirementVersion <= 0) {
		return Evidence{}, fmt.Errorf("%w: requirement ID and positive expected requirement version must be supplied together", ErrInvalid)
	}

	e := Evidence{
		DocketID: docketID, Source: source, Outcome: input.Outcome,
		Revision: strings.ToLower(input.Revision), Details: input.Details, RequirementID: input.RequirementID,
	}
	err := s.transact(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT lower(hex(randomblob(16))) FROM dockets WHERE id = ?`, docketID).Scan(&e.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: docket %q", ErrNotFound, docketID)
		}
		if err != nil {
			return err
		}
		if e.RequirementID != "" {
			err := tx.QueryRowContext(ctx, `SELECT version FROM requirements WHERE docket_id = ? AND id = ?`,
				docketID, e.RequirementID).Scan(&e.RequirementVersion)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: requirement %q in docket %q", ErrNotFound, e.RequirementID, docketID)
			}
			if err != nil {
				return err
			}
			if e.RequirementVersion != input.ExpectedRequirementVersion {
				return fmt.Errorf("%w: requirement %q expected version %d, current version %d",
					ErrRecordConflict, e.RequirementID, input.ExpectedRequirementVersion, e.RequirementVersion)
			}
		}
		sequence, err := recordActivity(ctx, tx, "evidence.record", e.ID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO evidence (id, docket_id, source, outcome, revision, details, requirement_id, requirement_version, activity_sequence)
VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, 0), ?)`,
			e.ID, e.DocketID, e.Source, e.Outcome, e.Revision, e.Details, e.RequirementID, e.RequirementVersion, sequence)
		if err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT occurred_at FROM activity WHERE sequence = ?`, sequence).Scan(&e.ObservedAt)
	})
	if err != nil {
		return Evidence{}, err
	}
	return e, nil
}

// ListEvidence returns a Docket's observations in recording order.
func (s *Store) ListEvidence(ctx context.Context, docketID string) ([]Evidence, error) {
	if _, err := s.Show(ctx, docketID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT e.id, e.source, e.outcome, e.revision, e.details, COALESCE(e.requirement_id, ''),
       COALESCE(e.requirement_version, 0), a.occurred_at
FROM evidence e JOIN activity a ON a.sequence = e.activity_sequence
WHERE e.docket_id = ?
ORDER BY e.activity_sequence`, docketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Evidence{}
	for rows.Next() {
		e := Evidence{DocketID: docketID}
		if err := rows.Scan(&e.ID, &e.Source, &e.Outcome, &e.Revision, &e.Details,
			&e.RequirementID, &e.RequirementVersion, &e.ObservedAt); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
