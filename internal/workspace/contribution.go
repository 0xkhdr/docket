package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"
)

const MaxContributionNoteBytes = 8 << 10

var ErrIdempotencyConflict = errors.New("idempotency key already used for a different note save")

// One receipt per successful scoped request: the actor and project identify
// its provenance, and the immutable document revision supplies its body hash.
const contributionSchema = `
CREATE TABLE note_contributions (
    project_id TEXT NOT NULL REFERENCES projects(id),
    actor_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    docket_id TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'note' CHECK (kind = 'note'),
    revision INTEGER NOT NULL,
    activity_sequence INTEGER NOT NULL UNIQUE REFERENCES activity(sequence),
    PRIMARY KEY (project_id, actor_id, idempotency_key),
    UNIQUE (docket_id, revision),
    FOREIGN KEY (docket_id, kind, revision) REFERENCES document_revisions(docket_id, kind, revision)
) STRICT;
`

type NoteContribution struct {
	DocketID         string
	ExpectedRevision int
	Body             string
	IdempotencyKey   string
}

type NoteContributionResult struct {
	DocketID string `json:"docket_id"`
	Revision int    `json:"revision"`
	Replayed bool   `json:"replayed"`
}

// ValidContributorActorID validates a local launch-configured actor label,
// not an authenticated identity.
func ValidContributorActorID(value string) bool { return validContributionToken(value) }

func validContributionToken(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == ':', c == '@', c == '-':
		default:
			return false
		}
	}
	return true
}

// SaveContributedNote authorizes and saves only a note in the configured project.
// An exact retry returns the original revision, even if it is no longer current.
func (s *Store) SaveContributedNote(ctx context.Context, projectID, actorID string, in NoteContribution) (NoteContributionResult, error) {
	if projectID == "" || in.DocketID == "" || !ValidContributorActorID(actorID) {
		return NoteContributionResult{}, fmt.Errorf("%w: project, Docket and valid contributor actor ID are required", ErrInvalid)
	}
	if !validContributionToken(in.IdempotencyKey) {
		return NoteContributionResult{}, fmt.Errorf("%w: idempotency key must contain 1–128 ASCII letters, digits or . _ : @ -", ErrInvalid)
	}
	if in.ExpectedRevision < 0 || len(in.Body) > MaxContributionNoteBytes || !utf8.ValidString(in.Body) {
		return NoteContributionResult{}, fmt.Errorf("%w: expected revision must be nonnegative and note body must be UTF-8 up to %d bytes", ErrInvalid, MaxContributionNoteBytes)
	}
	var out NoteContributionResult
	err := s.transact(ctx, func(tx *sql.Tx) error {
		var allowed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM dockets WHERE id = ? AND project_id = ?)`,
			in.DocketID, projectID).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return fmt.Errorf("%w: Docket not found in configured project", ErrNotFound)
		}
		var hash []byte
		err := tx.QueryRowContext(ctx, `SELECT docket_id, revision, sha256 FROM note_contributions
JOIN document_revisions USING (docket_id, kind, revision)
WHERE project_id = ? AND actor_id = ? AND idempotency_key = ?`, projectID, actorID, in.IdempotencyKey).
			Scan(&out.DocketID, &out.Revision, &hash)
		switch {
		case err == nil:
			requestHash := sha256.Sum256([]byte(in.Body))
			if out.DocketID != in.DocketID || out.Revision-1 != in.ExpectedRevision || !bytes.Equal(hash, requestHash[:]) {
				return ErrIdempotencyConflict
			}
			out.Replayed = true
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		doc := Document{DocketID: in.DocketID, Kind: "note", Body: in.Body}
		if err := s.saveDocumentRevision(ctx, tx, &doc, in.ExpectedRevision); err != nil {
			return err
		}
		sequence, err := recordActivity(ctx, tx, "contributor.note.save", in.DocketID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO note_contributions
(project_id, actor_id, idempotency_key, docket_id, revision, activity_sequence) VALUES (?, ?, ?, ?, ?, ?)`,
			projectID, actorID, in.IdempotencyKey, in.DocketID, doc.Revision, sequence)
		out = NoteContributionResult{DocketID: doc.DocketID, Revision: doc.Revision}
		return err
	})
	if err != nil {
		return NoteContributionResult{}, err
	}
	return out, nil
}
