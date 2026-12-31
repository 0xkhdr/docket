package main

import (
	"context"
	"errors"
	"strings"

	"github.com/0xkhdr/docket/internal/workspace"
)

type noteStore interface {
	ReadDocket(context.Context, string) (workspace.Docket, error)
	ReadDocument(context.Context, string, string) (workspace.Document, error)
	SaveDocument(context.Context, string, string, int, string) (workspace.Document, error)
}

var (
	errUnsaved = errors.New("there are unsaved edits")
	errNUL     = errors.New("the note contains a NUL byte and cannot be displayed without losing text")
)

type editor struct {
	store    noteStore
	docket   workspace.Docket
	base     workspace.Document
	draft    string
	conflict error
}

func (e *editor) dirty() bool { return e.draft != e.base.Body }

func (e *editor) checkDiscard(discard bool) error {
	if e.dirty() && !discard {
		return errUnsaved
	}
	return nil
}

// open also implements reload. Nothing changes until the whole target has
// loaded successfully, even when the user has authorized discard.
func (e *editor) open(ctx context.Context, id string, discard bool) error {
	if err := e.checkDiscard(discard); err != nil {
		return err
	}
	docket, err := e.store.ReadDocket(ctx, id)
	if err != nil {
		return err
	}
	doc, err := e.store.ReadDocument(ctx, docket.ID, workspace.Note)
	if errors.Is(err, workspace.ErrNotFound) {
		doc = workspace.Document{OwnerID: docket.ID, Kind: workspace.Note}
	} else if err != nil {
		return err
	}
	if strings.ContainsRune(doc.Body, 0) {
		return errNUL
	}
	e.docket, e.base, e.draft, e.conflict = docket, doc, doc.Body, nil
	return nil
}

func (e *editor) save(ctx context.Context) error {
	if e.conflict != nil {
		return e.conflict
	}
	if !e.dirty() {
		return nil
	}
	doc, err := e.store.SaveDocument(ctx, e.docket.ID, workspace.Note, e.base.Revision, e.draft)
	if err != nil {
		if errors.Is(err, workspace.ErrConflict) {
			e.conflict = err
		}
		return err
	}
	e.base = doc
	return nil
}
