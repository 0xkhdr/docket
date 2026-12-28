package main

import (
	"context"
	"fmt"

	"github.com/0xkhdr/docket/internal/framework"
	localgit "github.com/0xkhdr/docket/internal/git"
	"github.com/0xkhdr/docket/internal/workspace"
)

func attachCurrentBranch(ctx context.Context, s *workspace.Store, docketID string) (workspace.GitLink, error) {
	d, err := s.Show(ctx, docketID)
	if err != nil {
		return workspace.GitLink{}, err
	}
	p, err := s.Project(ctx, d.ProjectID)
	if err != nil {
		return workspace.GitLink{}, err
	}
	o, err := localgit.Observe(ctx, p.Path)
	if err != nil {
		return workspace.GitLink{}, err
	}
	if o.Detached {
		return workspace.GitLink{}, fmt.Errorf("%w: cannot link a detached HEAD as a branch", workspace.ErrInvalid)
	}
	return s.AttachGit(ctx, d.ProjectID, d.ID, workspace.GitObservation{Branch: o.Branch, Worktree: o.Root})
}

func linkedBranch(ctx context.Context, s *workspace.Store, docketID string) (workspace.GitLink, error) {
	d, err := s.Show(ctx, docketID)
	if err != nil {
		return workspace.GitLink{}, err
	}
	return s.GetGitLink(ctx, d.ProjectID, d.ID)
}

type categorizedChange struct {
	localgit.Change
	Categories []framework.ChangeCategory `json:"categories"`
}

type gitStatus struct {
	Root              string               `json:"root"`
	Branch            string               `json:"branch"`
	Detached          bool                 `json:"detached"`
	Dirty             bool                 `json:"dirty"`
	Profile           string               `json:"profile"`
	LaravelConfidence framework.Confidence `json:"laravel_confidence"`
	LaravelSignals    []string             `json:"laravel_signals,omitempty"`
	Changes           []categorizedChange  `json:"changes"`
}

func observeProject(ctx context.Context, s *workspace.Store, id string) (gitStatus, error) {
	project, err := s.Project(ctx, id)
	if err != nil {
		return gitStatus{}, err
	}
	observation, err := localgit.Observe(ctx, project.Path)
	if err != nil {
		return gitStatus{}, err
	}
	result := gitStatus{
		Root: observation.Root, Branch: observation.Branch, Detached: observation.Detached,
		Dirty: observation.Dirty, Profile: "generic", Changes: []categorizedChange{},
	}
	var profile framework.FrameworkProfile = framework.Generic{}
	laravel := framework.Laravel{}
	detected, err := laravel.Detect(ctx, framework.RepositoryView{Root: observation.Root})
	if err != nil {
		// An unreadable framework marker does not hide useful local Git status.
		result.LaravelConfidence = framework.Uncertain
	} else {
		result.LaravelConfidence = detected.Confidence
		result.LaravelSignals = detected.Signals
		if detected.Confidence == framework.Detected {
			profile = laravel
			result.Profile = "laravel"
		}
	}
	for _, change := range observation.Changes {
		result.Changes = append(result.Changes, categorizedChange{change, profile.Classify(change.Path)})
	}
	return result, nil
}
