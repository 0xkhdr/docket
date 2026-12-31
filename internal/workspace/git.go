package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/0xkhdr/docket/internal/gitobserve"
)

const schemaV3 = `
CREATE TABLE git_worktrees (
  owner_id TEXT PRIMARY KEY REFERENCES records(id),
  root TEXT NOT NULL,
  git_dir TEXT NOT NULL,
  common_dir TEXT NOT NULL,
  branch TEXT NOT NULL,
  head TEXT NOT NULL,
  detached INTEGER NOT NULL CHECK(detached IN (0,1)),
  dirty INTEGER NOT NULL CHECK(dirty IN (0,1)),
  observed_at TEXT NOT NULL,
  sample INTEGER NOT NULL DEFAULT 1
) STRICT;
CREATE TABLE git_evidence_links (
  evidence_id TEXT NOT NULL REFERENCES manual_evidence(id),
  requirement_id TEXT NOT NULL REFERENCES task_items(id),
  owner_id TEXT NOT NULL REFERENCES git_worktrees(owner_id),
  target_commit TEXT NOT NULL,
  PRIMARY KEY(evidence_id,requirement_id,owner_id,target_commit)
) STRICT;
PRAGMA user_version=3;
`

// GitContext is the last successful local sample, not a live state or a
// verification result. OwnerID identifies the direct registration.
type GitContext struct {
	OwnerID    string `json:"owner_id"`
	Root       string `json:"root"`
	GitDir     string `json:"git_dir"`
	CommonDir  string `json:"common_dir"`
	Branch     string `json:"branch"`
	HEAD       string `json:"head"`
	Detached   bool   `json:"detached"`
	Dirty      bool   `json:"dirty"`
	ObservedAt string `json:"observed_at"`
	sample     int
}

type GitSample struct {
	GitContext
	Profile        gitobserve.Profile `json:"profile"`
	ProfileWarning string             `json:"profile_warning,omitempty"`
	Changes        []GitPathHint      `json:"changes"`
}

type GitPathHint struct {
	XY                   string              `json:"xy"`
	Path                 string              `json:"path"`
	PathBytes            []byte              `json:"path_bytes_base64,omitempty"`
	OriginalPath         string              `json:"original_path,omitempty"`
	OriginalPathBytes    []byte              `json:"original_path_bytes_base64,omitempty"`
	Category             gitobserve.Category `json:"category"`
	OriginalCategory     gitobserve.Category `json:"original_category,omitempty"`
}

// RegisterGit is for explicit, trusted local operator input only. A task's
// registration takes precedence over its project's; neither is retargetable.
func (s *Store) RegisterGit(ctx context.Context, owner, root string) (GitSample, error) {
	var id string
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM records WHERE id=?`, owner).Scan(&id); err != nil {
		return GitSample{}, classify(err)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return GitSample{}, err
	}
	sample, err := sampleGit(ctx, owner, root)
	if err != nil {
		return GitSample{}, err
	}
	g := sample.GitContext
	err = s.write(ctx, func(c *sql.Conn) error {
		row, err := c.ExecContext(ctx, `INSERT INTO git_worktrees
			(owner_id,root,git_dir,common_dir,branch,head,detached,dirty,observed_at)
			VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(owner_id) DO NOTHING`,
			owner, g.Root, g.GitDir, g.CommonDir, g.Branch, g.HEAD, g.Detached, g.Dirty, g.ObservedAt)
		return requireGitWrite(row, err, "owner already has a registered worktree")
	})
	return sample, err
}

func requireGitWrite(result sql.Result, err error, message string) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return fmt.Errorf("%w: %s", ErrState, message)
	}
	return err
}

func findGit(ctx context.Context, q queryer, owner string) (GitContext, error) {
	var g GitContext
	err := q.QueryRowContext(ctx, `SELECT g.owner_id,g.root,g.git_dir,g.common_dir,
		g.branch,g.head,g.detached,g.dirty,g.observed_at,g.sample
		FROM records r JOIN git_worktrees g ON g.owner_id IN (r.id,r.project_id)
		WHERE r.id=? ORDER BY g.owner_id=r.id DESC LIMIT 1`, owner).
		Scan(&g.OwnerID, &g.Root, &g.GitDir, &g.CommonDir, &g.Branch, &g.HEAD, &g.Detached, &g.Dirty, &g.ObservedAt, &g.sample)
	return g, classify(err)
}

func (s *Store) ReadGit(ctx context.Context, owner string) (GitContext, error) {
	return findGit(ctx, s.db, owner)
}

func (s *Store) ObserveGit(ctx context.Context, owner string) (GitSample, error) {
	before, err := s.ReadGit(ctx, owner)
	if err != nil {
		return GitSample{}, err
	}
	// Resolve identity before starting Git. Observe still assumes trusted local
	// metadata without concurrent replacement, like the underlying observer.
	sample, err := sampleGit(ctx, before.OwnerID, before.Root, before)
	if err != nil {
		return GitSample{}, err
	}
	err = s.write(ctx, func(c *sql.Conn) error {
		current, err := findGit(ctx, c, owner)
		if err != nil {
			return err
		}
		if current.OwnerID != before.OwnerID || current.sample != before.sample {
			return fmt.Errorf("%w: worktree sample changed; retry observation", ErrState)
		}
		_, err = c.ExecContext(ctx, `UPDATE git_worktrees
			SET branch=?,head=?,detached=?,dirty=?,observed_at=?,sample=sample+1 WHERE owner_id=?`,
			sample.Branch, sample.HEAD, sample.Detached, sample.Dirty, sample.ObservedAt, before.OwnerID)
		return err
	})
	return sample, err
}

func sampleGit(ctx context.Context, owner, root string, expected ...GitContext) (GitSample, error) {
	var obs gitobserve.Observation
	var err error
	if len(expected) == 0 {
		obs, err = gitobserve.Observe(ctx, root)
	} else {
		g := expected[0]
		obs, err = gitobserve.ObserveRegistered(ctx, root, g.GitDir, g.CommonDir)
	}
	if err != nil {
		return GitSample{}, err
	}
	for _, path := range []string{obs.Root, obs.GitDir, obs.CommonDir} {
		if !utf8.ValidString(path) {
			return GitSample{}, fmt.Errorf("%w: worktree metadata paths must be UTF-8", ErrInvalid)
		}
	}
	g := GitContext{OwnerID: owner, Root: obs.Root, GitDir: obs.GitDir, CommonDir: obs.CommonDir,
		Branch: obs.Branch, HEAD: obs.HEAD, Detached: obs.Detached, Dirty: obs.Dirty(),
		ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	profile, err := worktreeProfile(obs.Root)
	out := GitSample{GitContext: g, Profile: profile, Changes: make([]GitPathHint, 0, len(obs.Changes))}
	if err != nil {
		out.ProfileWarning = "could not classify worktree composer.json; using generic hints"
	}
	for _, change := range obs.Changes {
		hint := profile.Hint(change)
		item := GitPathHint{XY: hint.XY, Path: hint.Path, OriginalPath: hint.OriginalPath, Category: hint.Category}
		if !utf8.ValidString(hint.Path) {
			item.PathBytes = []byte(hint.Path)
		}
		if hint.OriginalPath != "" {
			item.OriginalCategory = hint.OriginalCategory
			if !utf8.ValidString(hint.OriginalPath) {
				item.OriginalPathBytes = []byte(hint.OriginalPath)
			}
		}
		out.Changes = append(out.Changes, item)
	}
	return out, nil
}

func worktreeProfile(root string) (gitobserve.Profile, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return gitobserve.Generic, err
	}
	defer dir.Close()
	info, err := dir.Lstat("composer.json")
	if errors.Is(err, os.ErrNotExist) {
		return gitobserve.Generic, nil
	}
	if err != nil {
		return gitobserve.Generic, err
	}
	if !info.Mode().IsRegular() || info.Size() > gitobserve.MaxComposerBytes {
		return gitobserve.Generic, ErrInvalid
	}
	f, err := dir.Open("composer.json")
	if err != nil {
		return gitobserve.Generic, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, gitobserve.MaxComposerBytes+1))
	if err != nil {
		return gitobserve.Generic, err
	}
	return gitobserve.DetectProfile(b)
}
