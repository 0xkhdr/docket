package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const jiraImportSchema = `
CREATE UNIQUE INDEX dockets_by_id_project ON dockets(id, project_id);
CREATE TABLE jira_sources (
    docket_id TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL,
    instance TEXT NOT NULL,
    issue_id TEXT NOT NULL,
    latest_seen_updated_at TEXT NOT NULL,
    checked_at TEXT NOT NULL,
    review_needed INTEGER NOT NULL DEFAULT 0 CHECK (review_needed IN (0, 1)),
    UNIQUE (project_id, instance, issue_id),
    FOREIGN KEY (docket_id, project_id) REFERENCES dockets(id, project_id)
) STRICT;
CREATE TABLE jira_snapshots (
    docket_id TEXT NOT NULL REFERENCES jira_sources(docket_id),
    revision INTEGER NOT NULL CHECK (revision > 0),
    issue_key TEXT NOT NULL,
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    description_adf TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    captured_at TEXT NOT NULL,
    PRIMARY KEY (docket_id, revision)
) STRICT;
CREATE TRIGGER jira_snapshots_no_update BEFORE UPDATE ON jira_snapshots
BEGIN SELECT RAISE(ABORT, 'Jira snapshots are immutable'); END;
CREATE TRIGGER jira_snapshots_no_delete BEFORE DELETE ON jira_snapshots
BEGIN SELECT RAISE(ABORT, 'Jira snapshots are immutable'); END;
`

// ErrJiraStale indicates an older observation or conflicting content with the
// same provider timestamp. Neither is allowed to supersede a known snapshot.
var ErrJiraStale = errors.New("stale or conflicting Jira observation")

// JiraIssueInput is an already-fetched projection; workspace does not contact
// Jira. Instance is the site's HTTPS origin and IssueID is its stable issue ID,
// not its display key. Neither field carries credentials.
type JiraIssueInput struct {
	Instance       string          `json:"instance"`
	IssueID        string          `json:"issue_id"`
	Key            string          `json:"key"`
	Title          string          `json:"title"`
	Status         string          `json:"status"`
	DescriptionADF json.RawMessage `json:"description_adf"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type JiraSnapshot struct {
	JiraIssueInput
	Revision   int64     `json:"revision"`
	CapturedAt time.Time `json:"captured_at"`
}

type JiraSource struct {
	Docket              Docket       `json:"docket"`
	Latest              JiraSnapshot `json:"latest"`
	LatestSeenUpdatedAt time.Time    `json:"latest_seen_updated_at"`
	CheckedAt           time.Time    `json:"checked_at"`
	ReviewNeeded        bool         `json:"review_needed"`
}

func normalizeJiraIssue(in JiraIssueInput) (JiraIssueInput, error) {
	u, err := url.Parse(in.Instance)
	if err != nil || len(in.Instance) > 512 || u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(in.Instance, "#") ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return JiraIssueInput{}, fmt.Errorf("%w: Jira instance must be an HTTPS origin", ErrInvalid)
	}
	u.Host = strings.ToLower(u.Host)
	if u.Port() == "443" {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	}
	u.Host = strings.TrimSuffix(u.Host, ":")
	u.Path = ""
	in.Instance = u.String()
	for _, token := range []string{in.IssueID, in.Key} {
		if !validDecisionText(token, 256) || strings.ContainsFunc(token, func(r rune) bool {
			return unicode.IsControl(r) || unicode.IsSpace(r)
		}) {
			return JiraIssueInput{}, fmt.Errorf("%w: invalid Jira issue ID or key", ErrInvalid)
		}
	}
	in.Title, in.Status = strings.TrimSpace(in.Title), strings.TrimSpace(in.Status)
	if !validDecisionText(in.Title, 512) || !validDecisionText(in.Status, 512) {
		return JiraIssueInput{}, fmt.Errorf("%w: invalid Jira title or status", ErrInvalid)
	}
	in.UpdatedAt = in.UpdatedAt.UTC()
	if in.UpdatedAt.IsZero() || in.UpdatedAt.Year() < 1 || in.UpdatedAt.Year() > 9999 {
		return JiraIssueInput{}, fmt.Errorf("%w: invalid Jira updated time", ErrInvalid)
	}
	if len(in.DescriptionADF) == 0 {
		return in, nil
	}
	if len(in.DescriptionADF) > 2<<20 || !utf8.Valid(in.DescriptionADF) || !json.Valid(in.DescriptionADF) {
		return JiraIssueInput{}, fmt.Errorf("%w: invalid Jira description ADF", ErrInvalid)
	}
	// Compare a canonical JSON representation so formatting and object member
	// ordering are not treated as changes. Retain unknown ADF node types.
	decoder := json.NewDecoder(bytes.NewReader(in.DescriptionADF))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil || doc != nil && doc["type"] != "doc" {
		return JiraIssueInput{}, fmt.Errorf("%w: Jira description must be an ADF document or null", ErrInvalid)
	}
	in.DescriptionADF = nil
	if doc != nil {
		in.DescriptionADF, err = json.Marshal(doc)
		if err != nil {
			return JiraIssueInput{}, err
		}
	}
	return in, nil
}

const jiraSourceSelect = `SELECT d.id, d.project_id, d.title, d.stage, d.archived, d.version, d.blocked, d.paused,
    j.instance, j.issue_id, j.latest_seen_updated_at, j.checked_at, j.review_needed,
    s.revision, s.issue_key, s.title, s.status, s.description_adf, s.updated_at, s.captured_at
FROM jira_sources j JOIN dockets d ON d.id = j.docket_id
JOIN jira_snapshots s ON s.docket_id = j.docket_id
WHERE s.revision = (SELECT max(revision) FROM jira_snapshots WHERE docket_id = j.docket_id)`

func scanJiraSource(row recordScanner) (JiraSource, error) {
	var source JiraSource
	var seen, checked, updated, captured string
	var adf string
	snap := &source.Latest
	err := row.Scan(&source.Docket.ID, &source.Docket.ProjectID, &source.Docket.Title,
		&source.Docket.Stage, &source.Docket.Archived, &source.Docket.Version, &source.Docket.Blocked, &source.Docket.Paused,
		&snap.Instance, &snap.IssueID, &seen, &checked, &source.ReviewNeeded,
		&snap.Revision, &snap.Key, &snap.Title, &snap.Status, &adf, &updated, &captured)
	if err != nil {
		return JiraSource{}, err
	}
	if adf != "" {
		snap.DescriptionADF = json.RawMessage(adf)
	}
	if err := parseJiraTimes(seen, &source.LatestSeenUpdatedAt, checked, &source.CheckedAt); err != nil {
		return JiraSource{}, err
	}
	return source, parseJiraTimes(updated, &snap.UpdatedAt, captured, &snap.CapturedAt)
}

func parseJiraTimes(first string, a *time.Time, second string, b *time.Time) error {
	var err error
	*a, err = time.Parse(time.RFC3339Nano, first)
	if err != nil {
		return err
	}
	*b, err = time.Parse(time.RFC3339Nano, second)
	return err
}

func insertJiraSnapshot(ctx context.Context, tx *sql.Tx, docketID string, revision int64, issue JiraIssueInput, captured string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO jira_snapshots
(docket_id, revision, issue_key, title, status, description_adf, updated_at, captured_at) VALUES (?,?,?,?,?,?,?,?)`,
		docketID, revision, issue.Key, issue.Title, issue.Status, string(issue.DescriptionADF), issue.UpdatedAt.Format(time.RFC3339Nano), captured)
	return err
}

// GetJiraSource returns the local source and latest material snapshot. It works
// offline and on a read-only workspace.
func (s *Store) GetJiraSource(ctx context.Context, docketID string) (JiraSource, error) {
	return getJiraSource(ctx, s.db, docketID)
}

func getJiraSource(ctx context.Context, q documentQuerier, docketID string) (JiraSource, error) {
	source, err := scanJiraSource(q.QueryRowContext(ctx, jiraSourceSelect+` AND j.docket_id = ?`, docketID))
	if errors.Is(err, sql.ErrNoRows) {
		return JiraSource{}, fmt.Errorf("%w: Jira source for docket %q", ErrNotFound, docketID)
	}
	return source, err
}

// ImportJira returns the existing source on duplicate imports, without applying
// the supplied observation. Use RefreshJira to update an existing source.
// The boolean reports whether a Docket was created.
func (s *Store) ImportJira(ctx context.Context, projectID string, input JiraIssueInput) (JiraSource, bool, error) {
	in, err := normalizeJiraIssue(input)
	if err != nil {
		return JiraSource{}, false, err
	}
	if projectID == "" {
		return JiraSource{}, false, fmt.Errorf("%w: project ID is required", ErrInvalid)
	}
	var source JiraSource
	var docketID string
	created := false
	err = s.write(ctx, "jira.import", &docketID, func(tx *sql.Tx) (bool, error) {
		source, err = scanJiraSource(tx.QueryRowContext(ctx, jiraSourceSelect+`
AND j.project_id = ? AND j.instance = ? AND j.issue_id = ?`, projectID, in.Instance, in.IssueID))
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO dockets (id, project_id, title)
SELECT lower(hex(randomblob(16))), id, ? FROM projects WHERE id = ? RETURNING id`, in.Title, projectID).Scan(&docketID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("%w: project %q", ErrNotFound, projectID)
		}
		if err != nil {
			return false, err
		}
		now := recordNow()
		if _, err := tx.ExecContext(ctx, `INSERT INTO jira_sources
(docket_id, project_id, instance, issue_id, latest_seen_updated_at, checked_at) VALUES (?,?,?,?,?,?)`,
			docketID, projectID, in.Instance, in.IssueID, in.UpdatedAt.Format(time.RFC3339Nano), now); err != nil {
			return false, err
		}
		if err := insertJiraSnapshot(ctx, tx, docketID, 1, in, now); err != nil {
			return false, err
		}
		source, err = getJiraSource(ctx, tx, docketID)
		created = true
		return true, err
	})
	if err != nil {
		return JiraSource{}, false, err
	}
	return source, created, nil
}

// RefreshJira records an observation for the known source of a Docket. The
// boolean reports whether material content changed. Successful same-content
// observations advance freshness and the remote ordering watermark, but don't
// create a snapshot, activity event, or review marker.
func (s *Store) RefreshJira(ctx context.Context, docketID string, input JiraIssueInput) (JiraSource, bool, error) {
	in, err := normalizeJiraIssue(input)
	if err != nil {
		return JiraSource{}, false, err
	}
	var source JiraSource
	var changed bool
	err = s.write(ctx, "jira.refresh", &docketID, func(tx *sql.Tx) (bool, error) {
		current, err := getJiraSource(ctx, tx, docketID)
		if err != nil {
			return false, err
		}
		last := current.Latest
		if in.Instance != last.Instance || in.IssueID != last.IssueID {
			return false, fmt.Errorf("%w: observation does not match the docket's Jira source", ErrInvalid)
		}
		changed = in.Key != last.Key || in.Title != last.Title || in.Status != last.Status ||
			!bytes.Equal(in.DescriptionADF, last.DescriptionADF)
		if in.UpdatedAt.Before(current.LatestSeenUpdatedAt) || changed && in.UpdatedAt.Equal(current.LatestSeenUpdatedAt) {
			return false, ErrJiraStale
		}
		now := recordNow()
		if changed {
			if err := insertJiraSnapshot(ctx, tx, docketID, last.Revision+1, in, now); err != nil {
				return false, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jira_sources
SET latest_seen_updated_at = ?, checked_at = ?, review_needed = review_needed OR ? WHERE docket_id = ?`,
			in.UpdatedAt.Format(time.RFC3339Nano), now, changed, docketID); err != nil {
			return false, err
		}
		source, err = getJiraSource(ctx, tx, docketID)
		return changed, err
	})
	if err != nil {
		return JiraSource{}, false, err
	}
	return source, changed, nil
}

// ListJiraSnapshots returns material snapshots in revision order.
func (s *Store) ListJiraSnapshots(ctx context.Context, docketID string) ([]JiraSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT j.instance, j.issue_id, s.revision,
s.issue_key, s.title, s.status, s.description_adf, s.updated_at, s.captured_at
FROM jira_snapshots s JOIN jira_sources j USING (docket_id)
WHERE s.docket_id = ? ORDER BY s.revision`, docketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []JiraSnapshot
	for rows.Next() {
		var snap JiraSnapshot
		var adf, updated, captured string
		if err := rows.Scan(&snap.Instance, &snap.IssueID, &snap.Revision, &snap.Key, &snap.Title,
			&snap.Status, &adf, &updated, &captured); err != nil {
			return nil, err
		}
		if adf != "" {
			snap.DescriptionADF = json.RawMessage(adf)
		}
		if err := parseJiraTimes(updated, &snap.UpdatedAt, captured, &snap.CapturedAt); err != nil {
			return nil, err
		}
		history = append(history, snap)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(history) == 0 {
		return nil, fmt.Errorf("%w: Jira source for docket %q", ErrNotFound, docketID)
	}
	return history, nil
}
