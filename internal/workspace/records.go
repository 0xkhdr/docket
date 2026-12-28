package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const recordDocumentKindCheck = `
    CHECK (kind IN ('note', 'spec') OR (
        (kind GLOB 'requirement-*' OR kind GLOB 'finding-*' OR
         kind GLOB 'question-*' OR kind GLOB 'answer-*' OR kind GLOB 'step-*')
        AND length(substr(kind, instr(kind, '-') + 1)) = 32
        AND substr(kind, instr(kind, '-') + 1) NOT GLOB '*[^0-9a-f]*'
    ))`

// Widen the managed document key space without changing existing revision
// paths, digests, or note/spec pointers. Old tables have no other dependents.
const recordSchema = `
ALTER TABLE documents RENAME TO documents_v3;
ALTER TABLE document_revisions RENAME TO document_revisions_v3;
CREATE TABLE document_revisions (
    docket_id TEXT NOT NULL REFERENCES dockets(id),
    kind TEXT NOT NULL ` + recordDocumentKindCheck + `,
    revision INTEGER NOT NULL CHECK (revision > 0),
    path TEXT NOT NULL UNIQUE,
    sha256 BLOB NOT NULL CHECK (length(sha256) = 32),
    PRIMARY KEY (docket_id, kind, revision)
) STRICT;
CREATE TABLE documents (
    docket_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    revision INTEGER NOT NULL,
    PRIMARY KEY (docket_id, kind),
    FOREIGN KEY (docket_id, kind, revision) REFERENCES document_revisions(docket_id, kind, revision)
) STRICT;
INSERT INTO document_revisions SELECT * FROM document_revisions_v3;
INSERT INTO documents SELECT * FROM documents_v3;
DROP TABLE documents_v3;
DROP TABLE document_revisions_v3;

CREATE TABLE requirements (` + recordColumns + `,
    title TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'in_progress', 'addressed', 'verified', 'rejected', 'out_of_scope')),
    review_needed INTEGER NOT NULL DEFAULT 0 CHECK (review_needed IN (0, 1)),
    body_kind TEXT GENERATED ALWAYS AS ('requirement-' || id) VIRTUAL,
    FOREIGN KEY (docket_id, body_kind) REFERENCES documents(docket_id, kind),
    ` + recordSourceConstraints + `
) STRICT;
CREATE INDEX requirements_by_docket ON requirements(docket_id, created_at, id);

CREATE TABLE findings (` + recordColumns + `,
    title TEXT NOT NULL,
    body_kind TEXT GENERATED ALWAYS AS ('finding-' || id) VIRTUAL,
    FOREIGN KEY (docket_id, body_kind) REFERENCES documents(docket_id, kind),
    ` + recordSourceConstraints + `
) STRICT;
CREATE INDEX findings_by_docket ON findings(docket_id, created_at, id);

CREATE TABLE question_answers (
    docket_id TEXT NOT NULL,
    question_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    actor TEXT NOT NULL,
    answered_at TEXT NOT NULL,
    answer_kind TEXT GENERATED ALWAYS AS ('answer-' || question_id) VIRTUAL,
    PRIMARY KEY (docket_id, question_id, revision),
    FOREIGN KEY (docket_id, question_id) REFERENCES questions(docket_id, id),
    FOREIGN KEY (docket_id, answer_kind, revision) REFERENCES document_revisions(docket_id, kind, revision)
) STRICT;

CREATE TABLE questions (` + recordColumns + `,
    body_kind TEXT GENERATED ALWAYS AS ('question-' || id) VIRTUAL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'deferred', 'answered', 'resolved')),
    answer_revision INTEGER,
    UNIQUE (docket_id, id),
    CHECK ((status IN ('answered', 'resolved')) = (answer_revision IS NOT NULL)),
    FOREIGN KEY (docket_id, body_kind) REFERENCES documents(docket_id, kind),
    FOREIGN KEY (docket_id, id, answer_revision) REFERENCES question_answers(docket_id, question_id, revision),
    ` + recordSourceConstraints + `
) STRICT;
CREATE INDEX questions_by_docket ON questions(docket_id, created_at, id);

CREATE TABLE plan_steps (` + recordColumns + `,
    title TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position > 0),
    status TEXT NOT NULL DEFAULT 'todo'
        CHECK (status IN ('todo', 'in_progress', 'done', 'skipped', 'blocked')),
    body_kind TEXT GENERATED ALWAYS AS ('step-' || id) VIRTUAL,
    UNIQUE (docket_id, position),
    FOREIGN KEY (docket_id, body_kind) REFERENCES documents(docket_id, kind),
    ` + recordSourceConstraints + `
) STRICT;
`

const recordColumns = `
    id TEXT PRIMARY KEY NOT NULL,
    docket_id TEXT NOT NULL REFERENCES dockets(id),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    source_actor TEXT NOT NULL,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('local', 'document')),
    source_document_kind TEXT,
    source_document_revision INTEGER,
    source_anchor TEXT NOT NULL
`

const recordSourceConstraints = `
    CHECK ((source_kind = 'document') = (source_document_kind IS NOT NULL)),
    CHECK ((source_document_kind IS NULL) = (source_document_revision IS NULL)),
    CHECK (source_document_kind IS NULL OR source_document_kind IN ('note', 'spec')),
    FOREIGN KEY (docket_id, source_document_kind, source_document_revision)
        REFERENCES document_revisions(docket_id, kind, revision)
`

var (
	ErrRecordConflict    = errors.New("record version conflict")
	ErrInvalidTransition = errors.New("invalid lifecycle transition")
)

// RecordSource attributes the contribution; Actor is a label, not proof of
// identity. A document source pins an existing note/spec revision in the same
// Docket. Anchor is descriptive, not a path or a lookup key.
type RecordSource struct {
	Actor            string `json:"actor"`
	Kind             string `json:"kind"`
	DocumentKind     string `json:"document_kind,omitempty"`
	DocumentRevision int    `json:"document_revision,omitempty"`
	Anchor           string `json:"anchor,omitempty"`
}

type RecordMetadata struct {
	ID        string       `json:"id"`
	DocketID  string       `json:"docket_id"`
	Version   int64        `json:"version"`
	Source    RecordSource `json:"source"`
	CreatedAt string       `json:"created_at"`
	UpdatedAt string       `json:"updated_at"`
}

type RequirementStatus string

const (
	RequirementPending    RequirementStatus = "pending"
	RequirementInProgress RequirementStatus = "in_progress"
	RequirementAddressed  RequirementStatus = "addressed"
	RequirementVerified   RequirementStatus = "verified"
	RequirementRejected   RequirementStatus = "rejected"
	RequirementOutOfScope RequirementStatus = "out_of_scope"
)

type Requirement struct {
	RecordMetadata
	Title        string            `json:"title"`
	Body         string            `json:"body"`
	Status       RequirementStatus `json:"status"`
	ReviewNeeded bool              `json:"review_needed"`
}

type Finding struct {
	RecordMetadata
	Title string `json:"title"`
	Body  string `json:"body"`
}

type QuestionStatus string

const (
	QuestionOpen     QuestionStatus = "open"
	QuestionAnswered QuestionStatus = "answered"
	QuestionDeferred QuestionStatus = "deferred"
	QuestionResolved QuestionStatus = "resolved"
)

type Question struct {
	RecordMetadata
	Text       string         `json:"text"`
	Status     QuestionStatus `json:"status"`
	Answer     string         `json:"answer,omitempty"`
	AnsweredBy string         `json:"answered_by,omitempty"`
	AnsweredAt string         `json:"answered_at,omitempty"`
}

type PlanStepStatus string

const (
	PlanStepTodo       PlanStepStatus = "todo"
	PlanStepInProgress PlanStepStatus = "in_progress"
	PlanStepDone       PlanStepStatus = "done"
	PlanStepSkipped    PlanStepStatus = "skipped"
	PlanStepBlocked    PlanStepStatus = "blocked"
)

type PlanStep struct {
	RecordMetadata
	Title    string         `json:"title"`
	Notes    string         `json:"notes,omitempty"`
	Position int            `json:"position"`
	Status   PlanStepStatus `json:"status"`
}

func validRecordDocumentKind(kind string) bool {
	prefix, id, ok := strings.Cut(kind, "-")
	if !ok || len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return false
	}
	switch prefix {
	case "requirement", "finding", "question", "answer", "step":
		return true
	}
	return false
}

func normalizeRecordSource(source RecordSource) (RecordSource, error) {
	if source.Kind == "" {
		source.Kind = "local"
	}
	source.Actor = strings.TrimSpace(source.Actor)
	if source.Actor == "" {
		source.Actor = "local"
	}
	if !validDecisionText(source.Actor, 512) || source.Anchor != "" && !validDecisionText(source.Anchor, 4096) {
		return RecordSource{}, fmt.Errorf("%w: invalid source actor or anchor", ErrInvalid)
	}
	switch source.Kind {
	case "local":
		if source.DocumentKind == "" && source.DocumentRevision == 0 {
			return source, nil
		}
	case "document":
		if (source.DocumentKind == "note" || source.DocumentKind == "spec") && source.DocumentRevision > 0 {
			return source, nil
		}
	}
	return RecordSource{}, fmt.Errorf("%w: source must be local or identify a note/spec revision", ErrInvalid)
}

func validateRecordText(title, body string) error {
	if !validDecisionText(title, 512) || !validDecisionText(body, MaxDocumentBytes) {
		return fmt.Errorf("%w: nonblank UTF-8 title (up to 512 bytes) and body (up to %d bytes) required", ErrInvalid, MaxDocumentBytes)
	}
	return nil
}

const insertRecordColumns = `(id, docket_id, created_at, updated_at, source_actor, source_kind,
source_document_kind, source_document_revision, source_anchor`
const insertRecordValues = `?, ?, ?, ?, ?, ?, nullif(?, ''), nullif(?, 0), ?`

func (m RecordMetadata) insertArgs() []any {
	return []any{m.ID, m.DocketID, m.CreatedAt, m.UpdatedAt, m.Source.Actor, m.Source.Kind,
		m.Source.DocumentKind, m.Source.DocumentRevision, m.Source.Anchor}
}

func recordNow() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z") }

// createRecord shares allocation, provenance checks, and Markdown publication.
// Each workflow owns its own record insert and lifecycle.
func (s *Store) createRecord(ctx context.Context, m *RecordMetadata, kind, body string, insert func(*sql.Tx) error) error {
	source, err := normalizeRecordSource(m.Source)
	if err != nil {
		return err
	}
	m.Source = source
	m.Version = 1
	action := kind + ".create"
	if kind == "step" {
		action = "plan_step.create"
	}
	return s.write(ctx, action, &m.ID, func(tx *sql.Tx) (bool, error) {
		err := tx.QueryRowContext(ctx, `SELECT lower(hex(randomblob(16))) FROM dockets WHERE id = ?`, m.DocketID).Scan(&m.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("%w: docket %q", ErrNotFound, m.DocketID)
		}
		if err != nil {
			return false, err
		}
		if source.Kind == "document" {
			var exists bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM document_revisions
WHERE docket_id = ? AND kind = ? AND revision = ?)`, m.DocketID, source.DocumentKind, source.DocumentRevision).Scan(&exists)
			if err != nil {
				return false, err
			}
			if !exists {
				return false, fmt.Errorf("%w: source revision in docket %q", ErrNotFound, m.DocketID)
			}
		}
		m.CreatedAt = recordNow()
		m.UpdatedAt = m.CreatedAt
		if err := s.commitDocumentRevision(ctx, tx, Document{DocketID: m.DocketID, Kind: kind + "-" + m.ID, Revision: 1, Body: body}); err != nil {
			return false, err
		}
		return true, insert(tx)
	})
}

func (s *Store) CreateRequirement(ctx context.Context, docketID, title, body string, source RecordSource) (Requirement, error) {
	if err := validateRecordText(title, body); err != nil {
		return Requirement{}, err
	}
	r := Requirement{RecordMetadata: RecordMetadata{DocketID: docketID, Source: source}, Title: title, Body: body, Status: RequirementPending}
	if err := s.createRecord(ctx, &r.RecordMetadata, "requirement", body, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO requirements `+insertRecordColumns+`, title)
VALUES (`+insertRecordValues+`, ?)`, append(r.insertArgs(), title)...)
		return err
	}); err != nil {
		return Requirement{}, err
	}
	return r, nil
}

func (s *Store) CreateFinding(ctx context.Context, docketID, title, body string, source RecordSource) (Finding, error) {
	if err := validateRecordText(title, body); err != nil {
		return Finding{}, err
	}
	f := Finding{RecordMetadata: RecordMetadata{DocketID: docketID, Source: source}, Title: title, Body: body}
	if err := s.createRecord(ctx, &f.RecordMetadata, "finding", body, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO findings `+insertRecordColumns+`, title)
VALUES (`+insertRecordValues+`, ?)`, append(f.insertArgs(), title)...)
		return err
	}); err != nil {
		return Finding{}, err
	}
	return f, nil
}

func (s *Store) CreateQuestion(ctx context.Context, docketID, text string, source RecordSource) (Question, error) {
	if !validDecisionText(text, MaxDocumentBytes) {
		return Question{}, fmt.Errorf("%w: nonblank UTF-8 question required (up to %d bytes)", ErrInvalid, MaxDocumentBytes)
	}
	q := Question{RecordMetadata: RecordMetadata{DocketID: docketID, Source: source}, Text: text, Status: QuestionOpen}
	if err := s.createRecord(ctx, &q.RecordMetadata, "question", text, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO questions `+insertRecordColumns+`)
VALUES (`+insertRecordValues+`)`, q.insertArgs()...)
		return err
	}); err != nil {
		return Question{}, err
	}
	return q, nil
}

func (s *Store) CreatePlanStep(ctx context.Context, docketID, title, notes string, source RecordSource) (PlanStep, error) {
	if !validDecisionText(title, 512) || notes != "" && !validDecisionText(notes, MaxDocumentBytes) {
		return PlanStep{}, fmt.Errorf("%w: nonblank UTF-8 title (up to 512 bytes) and optional notes (up to %d bytes)", ErrInvalid, MaxDocumentBytes)
	}
	p := PlanStep{RecordMetadata: RecordMetadata{DocketID: docketID, Source: source}, Title: title, Notes: notes, Status: PlanStepTodo}
	if err := s.createRecord(ctx, &p.RecordMetadata, "step", notes, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `INSERT INTO plan_steps `+insertRecordColumns+`, title, position)
VALUES (`+insertRecordValues+`, ?, (SELECT coalesce(max(position), 0) + 1 FROM plan_steps WHERE docket_id = ?))
RETURNING position`, append(p.insertArgs(), title, docketID)...).Scan(&p.Position)
	}); err != nil {
		return PlanStep{}, err
	}
	return p, nil
}

const recordSelectColumns = `r.id, r.docket_id, r.version, r.created_at, r.updated_at, r.source_actor,
r.source_kind, coalesce(r.source_document_kind, ''), coalesce(r.source_document_revision, 0), r.source_anchor`

func (m *RecordMetadata) scanArgs() []any {
	return []any{&m.ID, &m.DocketID, &m.Version, &m.CreatedAt, &m.UpdatedAt, &m.Source.Actor, &m.Source.Kind,
		&m.Source.DocumentKind, &m.Source.DocumentRevision, &m.Source.Anchor}
}

// The row query pins each body digest in the same SQL snapshot as the
// lifecycle metadata. Reading immutable bytes later cannot mix versions.
const recordBodyJoin = ` JOIN documents d ON d.docket_id = r.docket_id AND d.kind = r.body_kind
JOIN document_revisions b ON (b.docket_id, b.kind, b.revision) = (d.docket_id, d.kind, d.revision)`

const (
	requirementSelect = `SELECT ` + recordSelectColumns + `, r.title, r.status, r.review_needed, b.path, b.sha256 FROM requirements r` + recordBodyJoin
	findingSelect     = `SELECT ` + recordSelectColumns + `, r.title, b.path, b.sha256 FROM findings r` + recordBodyJoin
	questionSelect    = `SELECT ` + recordSelectColumns + `, r.status, coalesce(qa.actor, ''), coalesce(qa.answered_at, ''),
b.path, b.sha256, a.path, a.sha256 FROM questions r` + recordBodyJoin + `
LEFT JOIN question_answers qa ON (qa.docket_id, qa.question_id, qa.revision) = (r.docket_id, r.id, r.answer_revision)
LEFT JOIN document_revisions a ON (a.docket_id, a.kind, a.revision) = (qa.docket_id, qa.answer_kind, qa.revision)`
	stepSelect = `SELECT ` + recordSelectColumns + `, r.title, r.position, r.status, b.path, b.sha256 FROM plan_steps r` + recordBodyJoin
)

type recordScanner interface{ Scan(...any) error }

func (s *Store) scanRequirement(row recordScanner) (Requirement, error) {
	var r Requirement
	var path string
	var hash []byte
	if err := row.Scan(append(r.scanArgs(), &r.Title, &r.Status, &r.ReviewNeeded, &path, &hash)...); err != nil {
		return Requirement{}, err
	}
	var err error
	r.Body, err = s.readRevisionBody(path, hash)
	return r, err
}

func (s *Store) scanFinding(row recordScanner) (Finding, error) {
	var f Finding
	var path string
	var hash []byte
	if err := row.Scan(append(f.scanArgs(), &f.Title, &path, &hash)...); err != nil {
		return Finding{}, err
	}
	var err error
	f.Body, err = s.readRevisionBody(path, hash)
	return f, err
}

func (s *Store) scanQuestion(row recordScanner) (Question, error) {
	var q Question
	var path string
	var answerPath sql.NullString
	var hash, answerHash []byte
	if err := row.Scan(append(q.scanArgs(), &q.Status, &q.AnsweredBy, &q.AnsweredAt, &path, &hash, &answerPath, &answerHash)...); err != nil {
		return Question{}, err
	}
	var err error
	q.Text, err = s.readRevisionBody(path, hash)
	if err == nil && answerPath.Valid {
		q.Answer, err = s.readRevisionBody(answerPath.String, answerHash)
	}
	return q, err
}

func (s *Store) scanPlanStep(row recordScanner) (PlanStep, error) {
	var p PlanStep
	var path string
	var hash []byte
	if err := row.Scan(append(p.scanArgs(), &p.Title, &p.Position, &p.Status, &path, &hash)...); err != nil {
		return PlanStep{}, err
	}
	var err error
	p.Notes, err = s.readRevisionBody(path, hash)
	return p, err
}

func getRecord[T any](ctx context.Context, q documentQuerier, query, docketID, id string, scan func(recordScanner) (T, error)) (T, error) {
	v, err := scan(q.QueryRowContext(ctx, query+` WHERE r.docket_id = ? AND r.id = ?`, docketID, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = fmt.Errorf("%w: record %q in docket %q", ErrNotFound, id, docketID)
	}
	return v, err
}

func listRecords[T any](ctx context.Context, s *Store, query, docketID, order string, scan func(recordScanner) (T, error)) ([]T, error) {
	if _, err := s.Show(ctx, docketID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query+` WHERE r.docket_id = ? ORDER BY `+order, docketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []T{}
	for rows.Next() {
		record, err := scan(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (s *Store) GetRequirement(ctx context.Context, docketID, id string) (Requirement, error) {
	return getRecord(ctx, s.db, requirementSelect, docketID, id, s.scanRequirement)
}

func (s *Store) ListRequirements(ctx context.Context, docketID string) ([]Requirement, error) {
	return listRecords(ctx, s, requirementSelect, docketID, `r.created_at, r.id`, s.scanRequirement)
}

func (s *Store) GetFinding(ctx context.Context, docketID, id string) (Finding, error) {
	return getRecord(ctx, s.db, findingSelect, docketID, id, s.scanFinding)
}

func (s *Store) ListFindings(ctx context.Context, docketID string) ([]Finding, error) {
	return listRecords(ctx, s, findingSelect, docketID, `r.created_at, r.id`, s.scanFinding)
}

func (s *Store) GetQuestion(ctx context.Context, docketID, id string) (Question, error) {
	return getRecord(ctx, s.db, questionSelect, docketID, id, s.scanQuestion)
}

func (s *Store) ListQuestions(ctx context.Context, docketID string) ([]Question, error) {
	return listRecords(ctx, s, questionSelect, docketID, `r.created_at, r.id`, s.scanQuestion)
}

func (s *Store) GetPlanStep(ctx context.Context, docketID, id string) (PlanStep, error) {
	return getRecord(ctx, s.db, stepSelect, docketID, id, s.scanPlanStep)
}

func (s *Store) ListPlanSteps(ctx context.Context, docketID string) ([]PlanStep, error) {
	return listRecords(ctx, s, stepSelect, docketID, `r.position`, s.scanPlanStep)
}

func invalidTransition[S ~string](from, to S) error {
	return fmt.Errorf("%w: %s → %s", ErrInvalidTransition, from, to)
}

func (m RecordMetadata) recordVersion() int64 { return m.Version }

func changeRecord[T interface{ recordVersion() int64 }](ctx context.Context, s *Store, query, action, docketID, id string, expected int64,
	scan func(recordScanner) (T, error), change func(*sql.Tx, T) error) (T, error) {
	var result T
	if expected < 1 {
		return result, fmt.Errorf("%w: a positive expected record version is required", ErrInvalid)
	}
	err := s.write(ctx, action, &id, func(tx *sql.Tx) (bool, error) {
		current, err := getRecord(ctx, tx, query, docketID, id, scan)
		if err != nil {
			return false, err
		}
		if actual := current.recordVersion(); expected != actual {
			return false, fmt.Errorf("%w: expected %d, current %d", ErrRecordConflict, expected, actual)
		}
		if err := change(tx, current); err != nil {
			return false, err
		}
		result, err = getRecord(ctx, tx, query, docketID, id, scan)
		return true, err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

func (s *Store) SetRequirementStatus(ctx context.Context, docketID, id string, expected int64, status RequirementStatus) (Requirement, error) {
	switch status {
	case RequirementPending, RequirementInProgress, RequirementAddressed, RequirementVerified, RequirementRejected, RequirementOutOfScope:
	default:
		return Requirement{}, fmt.Errorf("%w: unknown requirement status %q", ErrInvalid, status)
	}
	return changeRecord(ctx, s, requirementSelect, "requirement.status", docketID, id, expected, s.scanRequirement, func(tx *sql.Tx, r Requirement) error {
		// Verification is an explicit action from addressed, never derived
		// from a plan step or a finding. Terminal statuses can be reopened.
		switch {
		case r.Status == status,
			status == RequirementVerified && r.Status != RequirementAddressed,
			(r.Status == RequirementVerified || r.Status == RequirementRejected || r.Status == RequirementOutOfScope) && status != RequirementPending:
			return invalidTransition(r.Status, status)
		}
		_, err := tx.ExecContext(ctx, `UPDATE requirements SET status = ?, version = version + 1, updated_at = ?
WHERE docket_id = ? AND id = ?`, status, recordNow(), docketID, id)
		return err
	})
}

func (s *Store) AnswerQuestion(ctx context.Context, docketID, id string, expected int64, answer, actor string) (Question, error) {
	actor = strings.TrimSpace(actor)
	if !validDecisionText(answer, MaxDocumentBytes) || !validDecisionText(actor, 512) {
		return Question{}, fmt.Errorf("%w: nonblank UTF-8 answer and actor required", ErrInvalid)
	}
	return changeRecord(ctx, s, questionSelect, "question.answer", docketID, id, expected, s.scanQuestion, func(tx *sql.Tx, q Question) error {
		if q.Status != QuestionOpen && q.Status != QuestionDeferred {
			return invalidTransition(q.Status, QuestionAnswered)
		}
		// Pin the answer to the version that introduced it, even if future
		// reopenings and answers move the current pointer.
		next := q.Version + 1
		if err := s.commitDocumentRevision(ctx, tx, Document{DocketID: docketID, Kind: "answer-" + q.ID, Revision: int(next), Body: answer}); err != nil {
			return err
		}
		now := recordNow()
		if _, err := tx.ExecContext(ctx, `INSERT INTO question_answers (docket_id, question_id, revision, actor, answered_at)
VALUES (?, ?, ?, ?, ?)`, docketID, id, next, actor, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE questions SET status = 'answered', answer_revision = ?,
version = ?, updated_at = ? WHERE docket_id = ? AND id = ?`, next, next, now, docketID, id)
		return err
	})
}

// SetQuestionStatus can defer an open question, reopen a non-open question,
// or resolve an answered question. Use AnswerQuestion to supply an answer.
func (s *Store) SetQuestionStatus(ctx context.Context, docketID, id string, expected int64, status QuestionStatus) (Question, error) {
	switch status {
	case QuestionOpen, QuestionDeferred, QuestionAnswered, QuestionResolved:
	default:
		return Question{}, fmt.Errorf("%w: unknown question status %q", ErrInvalid, status)
	}
	return changeRecord(ctx, s, questionSelect, "question.status", docketID, id, expected, s.scanQuestion, func(tx *sql.Tx, q Question) error {
		switch {
		case status == QuestionOpen && q.Status != QuestionOpen,
			status == QuestionDeferred && q.Status == QuestionOpen:
			_, err := tx.ExecContext(ctx, `UPDATE questions SET status = ?, answer_revision = NULL,
version = version + 1, updated_at = ? WHERE docket_id = ? AND id = ?`, status, recordNow(), docketID, id)
			return err
		case status == QuestionResolved && q.Status == QuestionAnswered:
			_, err := tx.ExecContext(ctx, `UPDATE questions SET status = ?, version = version + 1, updated_at = ?
WHERE docket_id = ? AND id = ?`, status, recordNow(), docketID, id)
			return err
		default:
			return invalidTransition(q.Status, status)
		}
	})
}

func (s *Store) SetPlanStepStatus(ctx context.Context, docketID, id string, expected int64, status PlanStepStatus) (PlanStep, error) {
	switch status {
	case PlanStepTodo, PlanStepInProgress, PlanStepDone, PlanStepSkipped, PlanStepBlocked:
	default:
		return PlanStep{}, fmt.Errorf("%w: unknown plan step status %q", ErrInvalid, status)
	}
	return changeRecord(ctx, s, stepSelect, "plan_step.status", docketID, id, expected, s.scanPlanStep, func(tx *sql.Tx, p PlanStep) error {
		if p.Status == status || (p.Status == PlanStepDone || p.Status == PlanStepSkipped) && status != PlanStepTodo {
			return invalidTransition(p.Status, status)
		}
		_, err := tx.ExecContext(ctx, `UPDATE plan_steps SET status = ?, version = version + 1, updated_at = ?
WHERE docket_id = ? AND id = ?`, status, recordNow(), docketID, id)
		return err
	})
}
