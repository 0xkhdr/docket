package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var (
	ErrDecisionConflict = errors.New("decision version conflict")
	ErrDecisionAccepted = errors.New("decision is already accepted")
	ErrUnauthorized     = errors.New("local human approval required")
)

const (
	DecisionProposed = "proposed"
	DecisionAccepted = "accepted"
)

// Decision is the current view. Version advances on a revision or acceptance;
// Revision advances only when a revision is appended. AcceptedRevision is zero
// until acceptance, then identifies the permanently accepted text revision.
type Decision struct {
	ID               string `json:"id"`
	DocketID         string `json:"docket_id"`
	Text             string `json:"text"`
	Rationale        string `json:"rationale"`
	Status           string `json:"status"`
	Version          int64  `json:"version"`
	Revision         int64  `json:"revision"`
	AcceptedRevision int64  `json:"accepted_revision,omitempty"`
	AcceptedBy       string `json:"accepted_by,omitempty"`
}

// LocalHumanAuthority is an explicit assertion from a trusted local human
// interface, not authenticated OS identity. Agent interfaces must not expose
// AcceptDecision or construct this assertion on an agent's behalf.
type LocalHumanAuthority struct {
	Actor string
}

// This slice stores concise UTF-8 text as structured revision fields rather
// than broadening the M1 note/spec Markdown publication abstraction.
const decisionSelect = `
SELECT d.id, d.docket_id, r.text, r.rationale,
       CASE WHEN d.accepted_revision IS NULL THEN 'proposed' ELSE 'accepted' END,
       d.current_revision + (d.accepted_revision IS NOT NULL),
       d.current_revision, coalesce(d.accepted_revision, 0), coalesce(d.accepted_by, '')
FROM decisions d JOIN decision_revisions r
  ON r.decision_id = d.id AND r.revision = d.current_revision`

type decisionScanner interface{ Scan(...any) error }

func scanDecision(row decisionScanner) (Decision, error) {
	var d Decision
	err := row.Scan(&d.ID, &d.DocketID, &d.Text, &d.Rationale, &d.Status,
		&d.Version, &d.Revision, &d.AcceptedRevision, &d.AcceptedBy)
	return d, err
}

type decisionQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func getDecision(ctx context.Context, q decisionQueryer, id string) (Decision, error) {
	d, err := scanDecision(q.QueryRowContext(ctx, decisionSelect+` WHERE d.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Decision{}, fmt.Errorf("%w: decision %q", ErrNotFound, id)
	}
	return d, err
}

func (s *Store) GetDecision(ctx context.Context, id string) (Decision, error) {
	return getDecision(ctx, s.db, id)
}

func (s *Store) ListDecisions(ctx context.Context, docketID string) ([]Decision, error) {
	if _, err := s.Show(ctx, docketID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, decisionSelect+` WHERE d.docket_id = ? ORDER BY d.id`, docketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	decisions := []Decision{}
	for rows.Next() {
		d, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		decisions = append(decisions, d)
	}
	return decisions, rows.Err()
}

func validDecisionText(value string, maxBytes int) bool {
	return utf8.ValidString(value) && len(value) <= maxBytes &&
		strings.TrimSpace(value) != "" && !strings.ContainsRune(value, '\x00')
}

func validateDecisionBody(text, rationale string) error {
	if !validDecisionText(text, 4096) || !validDecisionText(rationale, 16384) {
		return fmt.Errorf("%w: nonblank UTF-8 decision text (up to 4096 bytes) and rationale (up to 16384 bytes) are required", ErrInvalid)
	}
	return nil
}

func insertDecisionRevision(ctx context.Context, tx *sql.Tx, id string, revision int64, text, rationale string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO decision_revisions(decision_id, revision, text, rationale)
VALUES (?, ?, ?, ?)`, id, revision, text, rationale)
	return err
}

func (s *Store) ProposeDecision(ctx context.Context, docketID, text, rationale string) (Decision, error) {
	if err := validateDecisionBody(text, rationale); err != nil {
		return Decision{}, err
	}
	var id string
	var d Decision
	err := s.write(ctx, "decision.propose", &id, func(tx *sql.Tx) (bool, error) {
		err := tx.QueryRowContext(ctx, `INSERT INTO decisions(id, docket_id, current_revision)
SELECT lower(hex(randomblob(16))), id, 1 FROM dockets WHERE id = ? RETURNING id`, docketID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("%w: docket %q", ErrNotFound, docketID)
		}
		if err != nil {
			return false, err
		}
		if err := insertDecisionRevision(ctx, tx, id, 1, text, rationale); err != nil {
			return false, err
		}
		d, err = getDecision(ctx, tx, id)
		return true, err
	})
	if err != nil {
		return Decision{}, err
	}
	return d, nil
}

func (s *Store) ReviseDecision(ctx context.Context, id string, expected int64, text, rationale string) (Decision, error) {
	if err := validateDecisionBody(text, rationale); err != nil {
		return Decision{}, err
	}
	return s.changeDecision(ctx, id, expected, "decision.revise", func(tx *sql.Tx, d Decision) error {
		next := d.Revision + 1
		if err := insertDecisionRevision(ctx, tx, id, next, text, rationale); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE decisions SET current_revision = ? WHERE id = ?`, next, id)
		return err
	})
}

func (s *Store) AcceptDecision(ctx context.Context, id string, expected int64, authority LocalHumanAuthority) (Decision, error) {
	actor := strings.TrimSpace(authority.Actor)
	if !validDecisionText(actor, 512) {
		return Decision{}, ErrUnauthorized
	}
	return s.changeDecision(ctx, id, expected, "decision.accept", func(tx *sql.Tx, d Decision) error {
		_, err := tx.ExecContext(ctx, `UPDATE decisions SET accepted_revision = ?, accepted_by = ? WHERE id = ?`,
			d.Revision, actor, id)
		return err
	})
}

func (s *Store) changeDecision(ctx context.Context, id string, expected int64, action string, change func(*sql.Tx, Decision) error) (Decision, error) {
	if expected < 1 {
		return Decision{}, fmt.Errorf("%w: a positive expected decision version is required", ErrInvalid)
	}
	var updated Decision
	err := s.write(ctx, action, &id, func(tx *sql.Tx) (bool, error) {
		// Store.write reserves the SQLite writer before this read, so checking
		// the version and applying the change cannot race another writer.
		current, err := getDecision(ctx, tx, id)
		if err != nil {
			return false, err
		}
		if current.Version != expected {
			return false, fmt.Errorf("%w: expected %d, current %d", ErrDecisionConflict, expected, current.Version)
		}
		if current.Status == DecisionAccepted {
			return false, ErrDecisionAccepted
		}
		if err := change(tx, current); err != nil {
			return false, err
		}
		updated, err = getDecision(ctx, tx, id)
		return true, err
	})
	if err != nil {
		return Decision{}, err
	}
	return updated, nil
}
