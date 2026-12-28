package main

import (
	"context"
	"flag"
	"io"

	"github.com/0xkhdr/docket/internal/workspace"
)

func recordCommand(args []string, stderr io.Writer) (
	action func(context.Context, *workspace.Store) (any, error), write bool,
) {
	if len(args) < 3 {
		return nil, false
	}
	kind, command, docketID := args[0], args[1], args[2]
	switch command {
	case "list":
		if len(args) != 3 {
			break
		}
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			switch kind {
			case "requirement":
				return s.ListRequirements(ctx, docketID)
			case "finding":
				return s.ListFindings(ctx, docketID)
			case "question":
				return s.ListQuestions(ctx, docketID)
			default:
				return s.ListPlanSteps(ctx, docketID)
			}
		}, false
	case "add":
		f := flag.NewFlagSet(kind+" add", flag.ContinueOnError)
		f.SetOutput(stderr)
		title := f.String("title", "", "record title or question")
		body := f.String("body", "", "record text or notes")
		sourceKind := f.String("source", "local", "source: local or document")
		document := f.String("source-document", "", "source document kind")
		revision := f.Int("source-revision", 0, "source document revision")
		anchor := f.String("source-anchor", "", "source excerpt or section")
		if f.Parse(args[3:]) != nil || f.NArg() != 0 || *title == "" || kind == "question" && *body != "" {
			break
		}
		source := workspace.RecordSource{
			Actor: "local:cli", Kind: *sourceKind, DocumentKind: *document,
			DocumentRevision: *revision, Anchor: *anchor,
		}
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			switch kind {
			case "requirement":
				return s.CreateRequirement(ctx, docketID, *title, *body, source)
			case "finding":
				return s.CreateFinding(ctx, docketID, *title, *body, source)
			case "question":
				return s.CreateQuestion(ctx, docketID, *title, source)
			default:
				return s.CreatePlanStep(ctx, docketID, *title, *body, source)
			}
		}, true
	case "status", "answer":
		if len(args) < 4 || kind == "finding" || (command == "answer" && kind != "question") {
			break
		}
		recordID := args[3]
		f := flag.NewFlagSet(kind+" "+command, flag.ContinueOnError)
		f.SetOutput(stderr)
		expected := f.Int64("expected", 0, "expected record version")
		inputFlag := "status"
		if command == "answer" {
			inputFlag = "text"
		}
		value := f.String(inputFlag, "", "new status or answer text")
		if f.Parse(args[4:]) != nil || f.NArg() != 0 || *expected <= 0 || *value == "" {
			break
		}
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			if command == "answer" {
				return s.AnswerQuestion(ctx, docketID, recordID, *expected, *value, "local:cli")
			}
			switch kind {
			case "requirement":
				return s.SetRequirementStatus(ctx, docketID, recordID, *expected, workspace.RequirementStatus(*value))
			case "question":
				return s.SetQuestionStatus(ctx, docketID, recordID, *expected, workspace.QuestionStatus(*value))
			default:
				return s.SetPlanStepStatus(ctx, docketID, recordID, *expected, workspace.PlanStepStatus(*value))
			}
		}, true
	}
	return nil, false
}
