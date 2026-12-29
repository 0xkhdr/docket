package main

import (
	"context"
	"flag"
	"io"

	"github.com/0xkhdr/docket/internal/workspace"
)

func evidenceCommand(args []string, stderr io.Writer) (
	action func(context.Context, *workspace.Store) (any, error), write bool,
) {
	if len(args) == 2 && args[0] == "list" {
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.ListEvidence(ctx, args[1])
		}, false
	}
	if len(args) < 2 || args[0] != "add" {
		return nil, false
	}
	f := flag.NewFlagSet("evidence add", flag.ContinueOnError)
	f.SetOutput(stderr)
	description := f.String("description", "", "what was checked")
	source := f.String("source", "local:cli", "who or what reported the result")
	outcome := f.String("outcome", "", "passed, failed, not_run, or unknown")
	commit := f.String("commit", "", "full commit ID")
	requirement := f.String("requirement", "", "optional requirement ID")
	expected := f.Int64("expected", 0, "expected requirement version")
	if f.Parse(args[2:]) != nil || f.NArg() != 0 || *description == "" || *outcome == "" || *commit == "" {
		return nil, false
	}
	return func(ctx context.Context, s *workspace.Store) (any, error) {
		return s.RecordEvidence(ctx, args[1], workspace.EvidenceInput{
			Source: *source, Details: *description, Outcome: workspace.EvidenceOutcome(*outcome),
			Revision: *commit, RequirementID: *requirement, ExpectedRequirementVersion: *expected,
		})
	}, true
}
