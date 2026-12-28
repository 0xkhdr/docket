package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/0xkhdr/docket/internal/report"
	"github.com/0xkhdr/docket/internal/workspace"
)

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
	return struct {
		Markdown string `json:"markdown"`
	}{report.RenderMRPR(input)}, nil
}
