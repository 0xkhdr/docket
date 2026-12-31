//go:build linux && cgo && gtk4

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/0xkhdr/docket/internal/workspace"
)

type noteEditor struct {
	store    *workspace.Store
	id       string
	revision int
	loaded   bool
	projects []workspace.Project
	dockets  []workspace.Docket
}

func (e *noteEditor) load(ctx context.Context) (string, error) {
	doc, err := e.store.ReadDocument(ctx, e.id, "note")
	if err != nil && !errors.Is(err, workspace.ErrNotFound) {
		return "", err
	}
	if strings.ContainsRune(doc.Body, 0) {
		return "", errors.New("note contains a NUL byte and cannot be edited in the prototype")
	}
	e.revision, e.loaded = doc.Revision, true
	return doc.Body, nil
}

func (e *noteEditor) save(ctx context.Context, body string) error {
	if !e.loaded {
		return errors.New("load the note before saving")
	}
	doc, err := e.store.SaveDocument(ctx, e.id, "note", e.revision, body)
	if err != nil {
		return fmt.Errorf("save note: %w", err)
	}
	e.revision = doc.Revision
	return nil
}
