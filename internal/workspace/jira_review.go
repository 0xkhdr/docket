package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type JiraFieldChange[T any] struct {
	Before T `json:"before"`
	After  T `json:"after"`
}

// JiraSnapshotDiff includes only changed fields. A missing ADF document is
// represented by JSON null within a description change.
type JiraSnapshotDiff struct {
	DocketID       string                            `json:"docket_id"`
	FromRevision   int64                             `json:"from_revision"`
	ToRevision     int64                             `json:"to_revision"`
	Key            *JiraFieldChange[string]          `json:"key,omitempty"`
	Title          *JiraFieldChange[string]          `json:"title,omitempty"`
	Status         *JiraFieldChange[string]          `json:"status,omitempty"`
	DescriptionADF *JiraFieldChange[json.RawMessage] `json:"description_adf,omitempty"`
}

// DiffJiraSnapshots compares two explicit revisions of one Docket's local
// Jira source. Either order is valid; equal revisions have no changes.
func (s *Store) DiffJiraSnapshots(ctx context.Context, docketID string, fromRevision, toRevision int64) (JiraSnapshotDiff, error) {
	if fromRevision <= 0 || toRevision <= 0 {
		return JiraSnapshotDiff{}, fmt.Errorf("%w: Jira revisions must be positive", ErrInvalid)
	}
	history, err := s.ListJiraSnapshots(ctx, docketID)
	if err != nil {
		return JiraSnapshotDiff{}, err
	}
	var from, to *JiraSnapshot
	for i := range history {
		snap := &history[i]
		if snap.Revision == fromRevision {
			from = snap
		}
		if snap.Revision == toRevision {
			to = snap
		}
	}
	if from == nil {
		return JiraSnapshotDiff{}, fmt.Errorf("%w: Jira revision %d for docket %q", ErrNotFound, fromRevision, docketID)
	}
	if to == nil {
		return JiraSnapshotDiff{}, fmt.Errorf("%w: Jira revision %d for docket %q", ErrNotFound, toRevision, docketID)
	}
	diff := JiraSnapshotDiff{
		DocketID: docketID, FromRevision: fromRevision, ToRevision: toRevision,
		Key: jiraStringChange(from.Key, to.Key), Title: jiraStringChange(from.Title, to.Title),
		Status: jiraStringChange(from.Status, to.Status),
	}
	// Import and refresh already canonicalize ADF before storing it.
	if !bytes.Equal(from.DescriptionADF, to.DescriptionADF) {
		diff.DescriptionADF = &JiraFieldChange[json.RawMessage]{Before: from.DescriptionADF, After: to.DescriptionADF}
	}
	return diff, nil
}

func jiraStringChange(before, after string) *JiraFieldChange[string] {
	if before == after {
		return nil
	}
	return &JiraFieldChange[string]{Before: before, After: after}
}

// JiraUpdateDraft is a plain-text proposal for manual review, not a Jira API
// payload. Key and SnapshotRevision refer to the last locally stored snapshot.
type JiraUpdateDraft struct {
	DocketID         string `json:"docket_id"`
	Instance         string `json:"instance"`
	IssueID          string `json:"issue_id"`
	Key              string `json:"key"`
	SnapshotRevision int64  `json:"snapshot_revision"`
	ReviewNeeded     bool   `json:"review_needed"`
	Body             string `json:"body"`
}

// DraftJiraUpdate combines explicitly supplied plain text (not verified by
// Docket) with counts from the recorded workflow. It does not infer completion,
// verification, or a Jira transition, and never persists or posts the result.
func (s *Store) DraftJiraUpdate(ctx context.Context, docketID, summary string) (JiraUpdateDraft, error) {
	summary = strings.TrimSpace(summary)
	if summary == "" || !utf8.ValidString(summary) || strings.ContainsRune(summary, 0) {
		return JiraUpdateDraft{}, fmt.Errorf("%w: a nonempty plain-text summary is required", ErrInvalid)
	}
	source, err := s.GetJiraSource(ctx, docketID)
	if err != nil {
		return JiraUpdateDraft{}, err
	}
	state, err := s.Resume(ctx, docketID)
	if err != nil {
		return JiraUpdateDraft{}, err
	}
	snap := source.Latest
	body := fmt.Sprintf(`Supplied summary:
%s

Recorded local workflow:
Open questions: %d
Blocked plan steps: %d
Todo or in-progress plan steps: %d
Requirements addressed or flagged for review: %d
Accepted decisions: %d`,
		summary, len(state.OpenQuestions), len(state.BlockedSteps), len(state.RemainingSteps),
		len(state.NeedsVerification), len(state.AcceptedDecisions))
	return JiraUpdateDraft{
		DocketID: docketID, Instance: snap.Instance, IssueID: snap.IssueID, Key: snap.Key,
		SnapshotRevision: snap.Revision, ReviewNeeded: source.ReviewNeeded, Body: body,
	}, nil
}
