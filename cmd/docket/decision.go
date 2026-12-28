package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/0xkhdr/docket/internal/workspace"
)

func decisionCommand(args []string, stdin io.Reader, stderr io.Writer) (
	action func(context.Context, *workspace.Store) (any, error), write bool,
) {
	if len(args) < 2 || args[1] == "" {
		return nil, false
	}
	id := args[1]
	flags := func() *flag.FlagSet {
		f := flag.NewFlagSet("decision "+args[0], flag.ContinueOnError)
		f.SetOutput(stderr)
		return f
	}
	switch args[0] {
	case "show":
		if len(args) == 2 {
			return func(ctx context.Context, s *workspace.Store) (any, error) {
				return s.GetDecision(ctx, id)
			}, false
		}
	case "list":
		if len(args) == 2 {
			return func(ctx context.Context, s *workspace.Store) (any, error) {
				return s.ListDecisions(ctx, id)
			}, false
		}
	case "propose", "revise":
		f := flags()
		text := f.String("text", "", "decision text")
		rationale := f.String("rationale", "", "decision rationale")
		var expected *int64
		if args[0] == "revise" {
			expected = f.Int64("expected", 0, "expected decision version")
		}
		if f.Parse(args[2:]) == nil && f.NArg() == 0 && *text != "" && *rationale != "" &&
			(expected == nil || *expected > 0) {
			return func(ctx context.Context, s *workspace.Store) (any, error) {
				if expected == nil {
					return s.ProposeDecision(ctx, id, *text, *rationale)
				}
				return s.ReviseDecision(ctx, id, *expected, *text, *rationale)
			}, true
		}
	case "accept":
		f := flags()
		expected := f.Int64("expected", 0, "expected decision version")
		if f.Parse(args[2:]) != nil || f.NArg() != 0 || *expected <= 0 {
			break
		}
		if !interactiveInput(stdin) {
			fmt.Fprintln(stderr, "docket: decision approval requires interactive terminal input")
			break
		}
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			d, err := s.GetDecision(ctx, id)
			if err != nil {
				return nil, err
			}
			if d.Version != *expected {
				return nil, fmt.Errorf("%w: expected %d, current %d", workspace.ErrDecisionConflict, *expected, d.Version)
			}
			if d.AcceptedRevision != 0 {
				return nil, workspace.ErrDecisionAccepted
			}
			if err := confirmDecision(stdin, stderr, id, d.Revision, d.Text, d.Rationale); err != nil {
				return nil, err
			}
			// Human review time does not count against the storage operation.
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			return s.AcceptDecision(saveCtx, id, *expected, workspace.LocalHumanAuthority{Actor: "local-human:cli"})
		}, true
	}
	return nil, false
}
