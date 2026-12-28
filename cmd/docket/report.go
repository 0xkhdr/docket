package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/0xkhdr/docket/internal/report"
	"github.com/0xkhdr/docket/internal/workspace"
)

func draftStandup(ctx context.Context, s *workspace.Store, docketID string, from, to time.Time) (any, error) {
	resume, err := s.Resume(ctx, docketID)
	if err != nil {
		return nil, err
	}
	input := report.StandupInput{
		Title: resume.Docket.Title,
		Period: fmt.Sprintf("%s to %s UTC (start inclusive, end exclusive; up to 50 most recent events)",
			from.Format(time.DateOnly), to.Format(time.DateOnly)),
	}
	for _, event := range resume.RecentActivity {
		at, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
		if err != nil {
			return nil, fmt.Errorf("invalid activity time: %w", err)
		}
		if !at.Before(from) && at.Before(to) {
			input.RecordedActivity = append(input.RecordedActivity, fmt.Sprintf("%s: %s — %s",
				at.UTC().Format(time.RFC3339), event.Action, event.Target))
		}
	}
	for _, step := range resume.BlockedSteps {
		input.Blockers = append(input.Blockers, step.Title)
	}
	if resume.NextAction != nil {
		input.Next = append(input.Next, resume.NextAction.Kind+": "+resume.NextAction.RecordID)
	}
	return markdownDraft{report.RenderStandup(input)}, nil
}

type markdownDraft struct {
	Markdown string `json:"markdown"`
}

func draftReport(ctx context.Context, s *workspace.Store, docketID string) (any, error) {
	resume, err := s.Resume(ctx, docketID)
	if err != nil {
		return nil, err
	}
	requirements, err := s.ListRequirements(ctx, docketID)
	if err != nil {
		return nil, err
	}
	input := report.DraftInput{Summary: report.ChangeSummary{Title: resume.Docket.Title}}
	for _, req := range requirements {
		input.Summary.Requirements = append(input.Summary.Requirements, report.Requirement{
			ID: req.ID, Description: req.Title, Revision: strconv.FormatInt(req.Version, 10),
		})
	}
	for _, decision := range resume.AcceptedDecisions {
		input.Summary.AcceptedDecisions = append(input.Summary.AcceptedDecisions, decision.Text)
	}
	if resume.GitLink != nil {
		input.Summary.References = append(input.Summary.References,
			fmt.Sprintf("Recorded local branch: %s", resume.GitLink.Branch))
	}
	return markdownDraft{report.RenderMRPR(input)}, nil
}
