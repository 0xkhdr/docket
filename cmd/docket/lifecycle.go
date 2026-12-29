package main

import (
	"context"
	"flag"
	"io"

	"github.com/0xkhdr/docket/internal/workspace"
)

func lifecycleCommand(args []string, stderr io.Writer) func(context.Context, *workspace.Store) (any, error) {
	command, id := args[0], args[1]
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(stderr)
	expected := f.Int("expected", 0, "expected Docket version")
	reason := f.String("reason", "", "reason for the change")
	var stage string
	var blocked, paused string
	if command == "stage" {
		f.StringVar(&stage, "stage", "", "new workflow stage")
	} else if command == "flags" {
		f.StringVar(&blocked, "blocked", "", "true or false")
		f.StringVar(&paused, "paused", "", "true or false")
	}
	if f.Parse(args[2:]) != nil || f.NArg() != 0 || *expected < 1 || *reason == "" ||
		command == "stage" && stage == "" ||
		command == "flags" && (!validFlag(blocked) || !validFlag(paused)) {
		return nil
	}
	return func(ctx context.Context, s *workspace.Store) (any, error) {
		switch command {
		case "archive":
			return s.ArchiveDocket(ctx, id, *expected, *reason)
		case "unarchive":
			return s.RestoreDocket(ctx, id, *expected, *reason)
		case "flags":
			return s.SetDocketFlags(ctx, id, *expected, blocked == "true", paused == "true", *reason)
		default:
			return s.SetDocketStage(ctx, id, *expected, stage, *reason)
		}
	}
}

func validFlag(value string) bool { return value == "true" || value == "false" }
