package main

import (
	"context"

	"github.com/0xkhdr/docket/internal/framework"
	localgit "github.com/0xkhdr/docket/internal/git"
	"github.com/0xkhdr/docket/internal/workspace"
)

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
