package main

import (
	"context"
	"errors"

	"github.com/0xkhdr/docket/internal/report"
	"github.com/0xkhdr/docket/internal/workspace"
)

func exportDocket(ctx context.Context, s *workspace.Store, id string) (any, error) {
	d, err := s.Show(ctx, id)
	if err != nil {
		return nil, err
	}
	read := func(kind string) (string, error) {
		doc, err := s.ReadDocument(ctx, d.ID, kind)
		if errors.Is(err, workspace.ErrNotFound) {
			return "", nil
		}
		return doc.Body, err
	}
	note, err := read("note")
	if err != nil {
		return nil, err
	}
	spec, err := read("spec")
	if err != nil {
		return nil, err
	}
	return markdownDraft{report.RenderDocketExport(d.Title, d.ID, d.Stage, d.Archived, note, spec)}, nil
}
