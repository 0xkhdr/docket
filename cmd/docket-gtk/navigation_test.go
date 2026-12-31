package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/0xkhdr/docket/internal/workspace"
)

func TestPickerAndLiteralContentSearch(t *testing.T) {
	ctx := context.Background()
	s, other, first, second := fixture(t)
	p, err := other.CreateProject(ctx, "Another project")
	if err != nil {
		t.Fatal(err)
	}
	twin, err := other.CreateDocket(ctx, p.ID, "First")
	if err != nil {
		t.Fatal(err)
	}
	titleOnly, err := other.CreateDocket(ctx, p.ID, "marker [x].*")
	if err != nil {
		t.Fatal(err)
	}
	save := func(id, kind string, rev int, body string) {
		t.Helper()
		if _, err := other.SaveDocument(ctx, id, kind, rev, body); err != nil {
			t.Fatal(err)
		}
	}
	save(first, workspace.Note, 0, "marker xZZ")
	save(second, workspace.Note, 0, "MARKER [X].*")
	save(second, workspace.Spec, 0, "marker [x].*")
	save(twin.ID, workspace.Note, 0, "marker [x].*")
	save(twin.ID, workspace.Note, 1, "no longer a match")
	save(titleOnly.ID, workspace.Spec, 0, "spec-only token")
	save(p.ID, workspace.Note, 0, "marker [x].*")

	rows, err := navigationRows(ctx, s, nil)
	if err != nil || len(rows) != 4 {
		t.Fatalf("picker: %+v, %v", rows, err)
	}
	if rows[0].openID != first || rows[2].openID != twin.ID ||
		!strings.Contains(rows[0].label, "Project: Example") ||
		!strings.Contains(rows[2].label, "Project: Another project") {
		t.Fatalf("picker did not distinguish same-name Dockets: %+v", rows)
	}
	e := &editor{store: s}
	if err := e.open(ctx, rows[0].openID, false); err != nil {
		t.Fatal(err)
	}
	e.draft = "unsaved-only token"
	before := *e
	query := "  Marker [x].* "
	rows, err = navigationRows(ctx, s, &query)
	if err != nil || len(rows) != 2 {
		t.Fatalf("literal content results: %+v, %v", rows, err)
	}
	var target string
	for _, row := range rows {
		if row.openID == "" {
			if !strings.Contains(row.label, "project Another project") {
				t.Fatalf("expected informational project hit: %+v", row)
			}
		} else {
			target = row.openID
			if !strings.Contains(row.label, "Matches: note, spec") {
				t.Fatalf("missing document kinds: %+v", row)
			}
		}
	}
	if target != second {
		t.Fatalf("wrong editable target: %q", target)
	}
	query = e.draft
	if rows, err := navigationRows(ctx, s, &query); err != nil || len(rows) != 0 {
		t.Fatalf("search exposed an unsaved draft: %+v, %v", rows, err)
	}
	query = "spec-only token"
	if rows, err := navigationRows(ctx, s, &query); err != nil || len(rows) != 1 || rows[0].openID != "" {
		t.Fatalf("Docket spec should be informational: %+v, %v", rows, err)
	}
	query = "  "
	if _, err := navigationRows(ctx, s, &query); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("blank search: %v", err)
	}
	if err := e.open(ctx, target, false); !errors.Is(err, errUnsaved) {
		t.Fatalf("search navigation without discard: %v", err)
	}
	save(second, workspace.Note, 1, "bad\x00body")
	if err := e.open(ctx, target, true); !errors.Is(err, errNUL) || *e != before {
		t.Fatalf("failed search navigation changed editor state: %+v, %v", e, err)
	}
	save(second, workspace.Note, 2, "newer than the search result")
	if err := e.open(ctx, target, true); err != nil || e.base.Revision != 3 || e.draft != "newer than the search result" {
		t.Fatalf("search navigation did not load the current note: %+v, %v", e, err)
	}
}
