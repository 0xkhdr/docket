// Package mcp delivers fixed-project, read-only Docket context over MCP stdio.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxRequestBytes  = 64 << 10
	maxResultBytes   = 16 << 10 // serialized structured content, before MCP text fallback
	MaxNameBytes     = 512
	MaxDocumentBytes = 8 << 10
)

var (
	// ErrNotFound covers both absent records and records outside the fixed project.
	ErrNotFound = errors.New("not found in this project")
	// ErrTooLarge indicates a read cannot be returned within the delivery limits.
	ErrTooLarge = errors.New("context exceeds size limit")
	errRead     = errors.New("context unavailable")
	idPattern   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// Reader is a trusted workspace adapter. It must enforce project membership before
// retrieving a Docket's document, map absent and foreign Dockets to ErrNotFound,
// and not return names or bodies beyond the exported limits. It must be safe
// for concurrent calls and respect context cancellation. An absent requested
// document on a visible Docket is represented by a nil Document, not ErrNotFound.
type Reader interface {
	ReadProject(ctx context.Context, projectID string) (Project, error)
	ReadDocketContext(ctx context.Context, projectID, docketID, documentKind string) (DocketContext, error)
}

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DocketContext struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Document  *Document `json:"document,omitempty"`
}

type Document struct {
	Kind     string `json:"kind"`
	Revision int    `json:"revision"`
	Body     string `json:"body"`
}

type docketQuery struct {
	DocketID string `json:"docket_id" jsonschema:"Docket ID (32 lowercase hexadecimal characters)"`
	Document string `json:"document,omitempty" jsonschema:"Optional current document: note or spec. Omit for metadata only."`
}

// ServeStdio runs one session on stdin/stdout. The launch-selected projectID
// cannot be changed by protocol requests. No diagnostics should go to stdout.
type NoteWriter func(ctx context.Context, docketID, requestID string, expected int, body string) (int, error)

func ServeStdio(ctx context.Context, reader Reader, projectID string, writers ...NoteWriter) error {
	server, err := newServer(reader, projectID)
	if err != nil {
		return err
	}
	if len(writers) == 1 && writers[0] != nil {
		addContribution(server, writers[0])
	}
	return server.Run(ctx, &sdk.StdioTransport{MaxLineLength: maxRequestBytes})
}

func newServer(reader Reader, projectID string) (*sdk.Server, error) {
	if reader == nil || !idPattern.MatchString(projectID) {
		return nil, errors.New("MCP requires a reader and an explicit valid project ID")
	}
	s := sdk.NewServer(&sdk.Implementation{Name: "docket"}, nil)
	sdk.AddTool(s, readTool("get_project", "Read metadata for the fixed project."), func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, Project, error) {
		p, err := reader.ReadProject(ctx, projectID)
		if err != nil {
			return nil, Project{}, publicError(err)
		}
		if p.ID != projectID {
			return nil, Project{}, ErrNotFound
		}
		return bounded(p, len(p.Name) > MaxNameBytes)
	})
	sdk.AddTool(s, readTool("get_docket_context", "Read one Docket in the fixed project, optionally with its current note or spec."), func(ctx context.Context, _ *sdk.CallToolRequest, q docketQuery) (*sdk.CallToolResult, DocketContext, error) {
		if !idPattern.MatchString(q.DocketID) {
			return nil, DocketContext{}, errors.New("invalid docket_id")
		}
		if q.Document != "" && q.Document != "note" && q.Document != "spec" {
			return nil, DocketContext{}, errors.New("document must be note or spec")
		}
		d, err := reader.ReadDocketContext(ctx, projectID, q.DocketID, q.Document)
		if err != nil {
			return nil, DocketContext{}, publicError(err)
		}
		if d.ProjectID != projectID || d.ID != q.DocketID {
			return nil, DocketContext{}, ErrNotFound
		}
		// A metadata-only request never returns body content, even if the adapter
		// supplied it. A document request must match the selected kind.
		if q.Document == "" {
			d.Document = nil
		}
		oversized := len(d.Name) > MaxNameBytes
		if doc := d.Document; doc != nil {
			if doc.Kind != q.Document || doc.Revision < 1 {
				return nil, DocketContext{}, errRead
			}
			oversized = oversized || len(doc.Body) > MaxDocumentBytes
		}
		return bounded(d, oversized)
	})
	return s, nil
}

func readTool(name, description string) *sdk.Tool {
	return &sdk.Tool{
		Name: name, Description: description,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
	}
}

func publicError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return ErrNotFound
	case errors.Is(err, ErrTooLarge):
		return ErrTooLarge
	default:
		// Workspace errors may contain local paths and other private diagnostics.
		return errRead
	}
}

func bounded[T any](value T, oversized bool) (*sdk.CallToolResult, T, error) {
	var zero T
	if oversized {
		return nil, zero, ErrTooLarge
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, zero, errRead
	}
	if len(b) > maxResultBytes {
		return nil, zero, ErrTooLarge
	}
	return nil, value, nil
}
