package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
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

func fullCommitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func draftReport(ctx context.Context, s *workspace.Store, docketID, commit string) (any, error) {
	resume, err := s.Resume(ctx, docketID)
	if err != nil {
		return nil, err
	}
	requirements, err := s.ListRequirements(ctx, docketID)
	if err != nil {
		return nil, err
	}
	input := report.DraftInput{Summary: report.ChangeSummary{Title: resume.Docket.Title}}
	if commit != "" {
		input.Target = report.Target{Kind: report.Commit, Revision: strings.ToLower(commit)}
	}
	records, err := s.ListEvidence(ctx, docketID)
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		at, err := time.Parse(time.RFC3339Nano, record.ObservedAt)
		if err != nil {
			return nil, fmt.Errorf("invalid evidence time: %w", err)
		}
		outcome := report.Outcome(record.Outcome)
		if record.Outcome == workspace.EvidenceNotRun {
			outcome = report.NotRun
		}
		item := report.Evidence{
			ID: record.ID, Description: record.Details, Source: record.Source,
			CapturedAt: at, Outcome: outcome, RequirementID: record.RequirementID,
			Target: report.Target{Kind: report.Commit, Revision: record.Revision},
			// User-entered results are reports, not checks executed by Docket.
		}
		if record.RequirementID != "" {
			item.RequirementRevision = strconv.FormatInt(record.RequirementVersion, 10)
		}
		input.Evidence = append(input.Evidence, item)
	}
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
