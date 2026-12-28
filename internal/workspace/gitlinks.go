package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const gitLinkSchema = `
CREATE TABLE git_links (
    docket_id TEXT PRIMARY KEY NOT NULL REFERENCES dockets(id),
    branch TEXT NOT NULL CHECK (length(branch) > 0),
    version INTEGER NOT NULL CHECK (version = 1)
) STRICT;
`

// GitObservation comes from the caller's local Git inspection. Branch is the
// validated short local branch name; Worktree is the canonical Git root.
type GitObservation struct {
	Branch   string
	Worktree string
}

// GitLink describes an explicit association, not current Git state or evidence
// of work performed. Worktree is the registered project path.
type GitLink struct {
	DocketID  string `json:"docket_id"`
	ProjectID string `json:"project_id"`
	Branch    string `json:"branch"`
	Worktree  string `json:"worktree"`
	Version   int    `json:"version"`
}

// AttachGit records the initial observation for a Docket in the given project.
// Identical repeats are no-ops; changing an association is not supported.
func (s *Store) AttachGit(ctx context.Context, projectID, docketID string, observed GitObservation) (GitLink, error) {
	if observed.Branch == "" || !utf8.ValidString(observed.Branch) || strings.ContainsRune(observed.Branch, 0) || observed.Worktree == "" {
		return GitLink{}, fmt.Errorf("%w: a local branch and canonical worktree are required", ErrInvalid)
	}
	link := GitLink{DocketID: docketID, ProjectID: projectID, Version: 1}
	err := s.write(ctx, "git.attach", &docketID, func(tx *sql.Tx) (bool, error) {
		var branch sql.NullString
		err := tx.QueryRowContext(ctx, `
SELECT p.path, g.branch
FROM dockets d JOIN projects p ON p.id = d.project_id
LEFT JOIN git_links g ON g.docket_id = d.id
WHERE d.id = ? AND p.id = ?`, docketID, projectID).Scan(&link.Worktree, &branch)
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("%w: docket %q in project %q", ErrNotFound, docketID, projectID)
		}
		if err != nil {
			return false, err
		}
		if observed.Worktree != link.Worktree {
			return false, fmt.Errorf("%w: observed worktree must match the registered project path", ErrInvalid)
		}
		link.Branch = observed.Branch
		if branch.Valid {
			if branch.String != link.Branch {
				return false, fmt.Errorf("%w: docket already has a Git association; replacement is not supported", ErrInvalid)
			}
			return false, nil
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO git_links(docket_id, branch, version) VALUES (?, ?, ?)`,
			link.DocketID, link.Branch, link.Version)
		return true, err
	})
	if err != nil {
		return GitLink{}, err
	}
	return link, nil
}

func (s *Store) GetGitLink(ctx context.Context, projectID, docketID string) (GitLink, error) {
	link := GitLink{DocketID: docketID, ProjectID: projectID}
	err := s.db.QueryRowContext(ctx, `
SELECT g.branch, p.path, g.version
FROM git_links g JOIN dockets d ON d.id = g.docket_id
JOIN projects p ON p.id = d.project_id
WHERE d.id = ? AND p.id = ?`, docketID, projectID).Scan(&link.Branch, &link.Worktree, &link.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return GitLink{}, fmt.Errorf("%w: Git association for docket %q in project %q", ErrNotFound, docketID, projectID)
	}
	if err != nil {
		return GitLink{}, err
	}
	return link, nil
}
