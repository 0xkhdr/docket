package mcp

import (
	"context"
	"errors"
	"regexp"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	ContributionLabel = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`).MatchString
	ErrStale          = errors.New("stale note revision; reload before saving")
	ErrRequestReuse   = errors.New("request ID already used for a different contribution")
)

type contribution struct {
	DocketID  string `json:"docket_id"`
	RequestID string `json:"request_id"`
	Expected  *int   `json:"expected_revision"`
	Body      string `json:"body"`
}

type savedNote struct {
	Revision int `json:"revision"`
}

func addContribution(s *sdk.Server, write NoteWriter) {
	sdk.AddTool(s, &sdk.Tool{
		Name:        "save_docket_note",
		Description: "Save a local note in this project. Use revision 0 if absent; reuse the same request ID only for an exact retry.",
		Annotations: &sdk.ToolAnnotations{IdempotentHint: true},
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in contribution) (*sdk.CallToolResult, savedNote, error) {
		if !idPattern.MatchString(in.DocketID) || !ContributionLabel(in.RequestID) || in.Expected == nil || *in.Expected < 0 || len(in.Body) > MaxDocumentBytes {
			return nil, savedNote{}, errors.New("invalid note contribution")
		}
		revision, err := write(ctx, in.DocketID, in.RequestID, *in.Expected, in.Body)
		if errors.Is(err, ErrStale) || errors.Is(err, ErrRequestReuse) {
			return nil, savedNote{}, err
		}
		if err != nil {
			return nil, savedNote{}, publicError(err)
		}
		return nil, savedNote{Revision: revision}, nil
	})
}
