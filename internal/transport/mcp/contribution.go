package mcp

import (
	"context"
	"errors"

	"github.com/0xkhdr/docket/internal/workspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const saveNoteTool = "save_docket_note"

type saveNoteInput struct {
	DocketID         string `json:"docket_id" jsonschema:"Docket ID in the configured project"`
	ExpectedRevision int    `json:"expected_revision" jsonschema:"Current note revision; use 0 only to create a note"`
	Body             string `json:"body" jsonschema:"Complete replacement note as UTF-8 Markdown (up to 8 KiB)"`
	IdempotencyKey   string `json:"idempotency_key" jsonschema:"Unique key within this project and actor; reuse only for an exact retry"`
}

func (s *scope) addContributionTool(server *mcp.Server) {
	closedWorld := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        saveNoteTool,
		Description: "Save a new local note revision in the configured project. Requires the expected revision and an idempotency key. Does not approve or publish anything.",
		Annotations: &mcp.ToolAnnotations{
			OpenWorldHint: &closedWorld, DestructiveHint: &closedWorld, IdempotentHint: true,
		},
	}, s.saveNote)
}

func (s *scope) saveNote(ctx context.Context, _ *mcp.CallToolRequest, in saveNoteInput) (*mcp.CallToolResult, workspace.NoteContributionResult, error) {
	if !validID(in.DocketID) {
		return nil, workspace.NoteContributionResult{}, errors.New("invalid Docket ID")
	}
	out, err := s.store.SaveContributedNote(ctx, s.projectID, s.config.ActorID, workspace.NoteContribution{
		DocketID: in.DocketID, ExpectedRevision: in.ExpectedRevision, Body: in.Body, IdempotencyKey: in.IdempotencyKey,
	})
	switch {
	case err == nil:
	case errors.Is(err, workspace.ErrNotFound):
		err = errors.New("Docket not found in configured project")
	case errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrInvalid), errors.Is(err, workspace.ErrIdempotencyConflict):
		// These validation errors do not contain workspace paths or stored content.
	default:
		err = errors.New("could not save Docket note")
	}
	return nil, out, err
}
