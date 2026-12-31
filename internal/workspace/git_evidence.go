package workspace

import (
	"context"
	"database/sql"
	"fmt"
)

// GitEvidenceLink anchors an existing manual claim. Comparison is only against
// the last successful sample, never against live Git or dirty file contents.
type GitEvidenceLink struct {
	EvidenceID    string `json:"evidence_id"`
	RequirementID string `json:"requirement_id"`
	GitOwnerID    string `json:"git_owner_id"`
	TargetCommit  string `json:"target_commit"`
	ObservedHEAD  string `json:"observed_head"`
	ObservedAt    string `json:"observed_at"`
	ObservedDirty bool   `json:"observed_dirty"`
	CommitStatus  string `json:"commit_status"`
}

func (l *GitEvidenceLink) compareCommit() {
	switch l.ObservedHEAD {
	case "":
		l.CommitStatus = "unknown"
	case l.TargetCommit:
		l.CommitStatus = "matches_last_observation"
	default:
		l.CommitStatus = "stale"
	}
}

func (s *Store) LinkGitEvidence(ctx context.Context, task, evidence, requirement, target string) (GitEvidenceLink, error) {
	var link GitEvidenceLink
	err := s.editTask(ctx, task, func(c *sql.Conn) error {
		g, err := findGit(ctx, c, task)
		if err != nil {
			return err
		}
		if target == "" || target != g.HEAD {
			return fmt.Errorf("%w: target must equal the full HEAD of the last successful worktree sample", ErrInvalid)
		}
		err = c.QueryRowContext(ctx, `SELECT e.id,i.id FROM manual_evidence e JOIN task_items i
			ON i.task_id=e.task_id WHERE e.task_id=? AND e.id=? AND i.id=? AND i.kind='requirement'`,
			task, evidence, requirement).Scan(&link.EvidenceID, &link.RequirementID)
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, `INSERT INTO git_evidence_links(evidence_id,requirement_id,owner_id,target_commit)
			VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, evidence, requirement, g.OwnerID, target)
		link.GitOwnerID, link.TargetCommit = g.OwnerID, target
		link.ObservedHEAD, link.ObservedAt, link.ObservedDirty = g.HEAD, g.ObservedAt, g.Dirty
		link.compareCommit()
		return err
	})
	return link, err
}

func (s *Store) ListGitEvidence(ctx context.Context, task string) ([]GitEvidenceLink, error) {
	if _, err := s.ReadTask(ctx, task); err != nil {
		return nil, err
	}
	return collect(ctx, s.db, func(r *sql.Rows) (l GitEvidenceLink, err error) {
		err = r.Scan(&l.EvidenceID, &l.RequirementID, &l.GitOwnerID, &l.TargetCommit,
			&l.ObservedHEAD, &l.ObservedAt, &l.ObservedDirty)
		l.compareCommit()
		return
	}, `SELECT l.evidence_id,l.requirement_id,l.owner_id,l.target_commit,g.head,g.observed_at,g.dirty
	    FROM git_evidence_links l JOIN manual_evidence e ON e.id=l.evidence_id
	    JOIN git_worktrees g ON g.owner_id=l.owner_id WHERE e.task_id=? ORDER BY l.rowid`, task)
}
