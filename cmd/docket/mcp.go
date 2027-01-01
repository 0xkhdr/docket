package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/0xkhdr/docket/internal/mcp"
	"github.com/0xkhdr/docket/internal/workspace"
)

func runMCP(ctx context.Context, root string, explicitWorkspace, machine bool, args []string, stderr io.Writer) int {
	fail := func(code int, err error) int {
		fmt.Fprintln(stderr, "docket mcp:", err)
		return code
	}
	if machine {
		return fail(2, errors.New("--json is not supported; stdout is reserved for MCP"))
	}
	flags := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	project := flags.String("project", "", "project ID")
	contributor := flags.String("contributor", "", "enable note contributions with this audit actor")
	if len(args) == 0 || args[0] != "serve" || flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *project == "" {
		return fail(2, errors.New("usage: docket [--workspace PATH] mcp serve --project PROJECT [--contributor ACTOR]"))
	}
	if *contributor != "" && !mcp.ContributionLabel(*contributor) {
		return fail(2, errors.New("invalid contributor actor label"))
	}
	if explicitWorkspace && root == "" {
		return fail(2, errors.New("empty --workspace"))
	}
	if root == "" {
		var err error
		root, err = defaultWorkspace()
		if err != nil {
			return fail(1, err)
		}
	}
	reader, err := workspace.OpenProjectReader(ctx, root, *project)
	switch {
	case errors.Is(err, workspace.ErrInvalid):
		return fail(2, errors.New("--project must be a 32-character lowercase hexadecimal ID"))
	case errors.Is(err, workspace.ErrNotFound):
		return fail(4, errors.New("project not found"))
	case errors.Is(err, os.ErrNotExist):
		return fail(4, errors.New("workspace not found"))
	case err != nil:
		return fail(1, err)
	}
	defer reader.Close()
	var writer mcp.NoteWriter
	if *contributor != "" {
		store, err := workspace.OpenExisting(ctx, root)
		if err != nil {
			return fail(1, err)
		}
		defer store.Close()
		writer = func(ctx context.Context, owner, request string, expected int, body string) (int, error) {
			rev, err := store.ContributeNote(ctx, *project, *contributor, request, owner, expected, body)
			switch {
			case errors.Is(err, workspace.ErrConflict):
				err = mcp.ErrStale
			case errors.Is(err, workspace.ErrRequestReuse):
				err = mcp.ErrRequestReuse
			default:
				err = mcpReadError(err)
			}
			return rev, err
		}
	}
	if err := mcp.ServeStdio(ctx, mcpWorkspaceReader{reader, *project}, *project, writer); err != nil {
		return fail(1, err)
	}
	return 0
}

type mcpWorkspaceReader struct {
	reader  *workspace.ProjectReader
	project string
}

func (r mcpWorkspaceReader) ReadProject(ctx context.Context, project string) (mcp.Project, error) {
	if project != r.project {
		return mcp.Project{}, mcp.ErrNotFound
	}
	p, err := r.reader.ReadProject(ctx)
	if err != nil {
		return mcp.Project{}, mcpReadError(err)
	}
	if len(p.Name) > mcp.MaxNameBytes {
		return mcp.Project{}, mcp.ErrTooLarge
	}
	return mcp.Project{ID: p.ID, Name: p.Name}, nil
}

func (r mcpWorkspaceReader) ReadDocketContext(ctx context.Context, project, id, kind string) (mcp.DocketContext, error) {
	if project != r.project {
		return mcp.DocketContext{}, mcp.ErrNotFound
	}
	d, doc, err := r.reader.ReadDocket(ctx, id, kind)
	if err != nil {
		return mcp.DocketContext{}, mcpReadError(err)
	}
	if len(d.Name) > mcp.MaxNameBytes || (doc != nil && len(doc.Body) > mcp.MaxDocumentBytes) {
		return mcp.DocketContext{}, mcp.ErrTooLarge
	}
	result := mcp.DocketContext{ID: d.ID, ProjectID: d.ProjectID, Name: d.Name}
	if doc != nil {
		result.Document = &mcp.Document{Kind: doc.Kind, Revision: doc.Revision, Body: doc.Body}
	}
	return result, nil
}

func mcpReadError(err error) error {
	if errors.Is(err, workspace.ErrNotFound) {
		return mcp.ErrNotFound
	}
	return err
}
