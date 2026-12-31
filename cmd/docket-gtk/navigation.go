package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/0xkhdr/docket/internal/workspace"
)

type navigationStore interface {
	ListTasks(context.Context, string, bool) ([]workspace.Task, error)
	ListProjects(context.Context) ([]workspace.Project, error)
	Search(context.Context, string) ([]workspace.SearchHit, error)
}

type navigationRow struct {
	label  string
	openID string // Empty for results that cannot open a Docket note.
}

// A nil query lists Dockets; a non-nil query searches committed content.
func navigationRows(ctx context.Context, store navigationStore, query *string) ([]navigationRow, error) {
	var tasks []workspace.Task
	var hits []workspace.SearchHit
	var err error
	if query == nil {
		tasks, err = store.ListTasks(ctx, "", true)
	} else {
		hits, err = store.Search(ctx, *query)
	}
	if err != nil {
		return nil, err
	}
	projects, err := store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(projects))
	for _, project := range projects {
		names[project.ID] = project.Name
	}
	label := func(name, id, projectID string) string {
		if projectID == "" {
			return fmt.Sprintf("%s (%s)", name, id)
		}
		return fmt.Sprintf("%s (%s) — Project: %s (%s)", name, id, names[projectID], projectID)
	}
	var rows []navigationRow
	for _, task := range tasks {
		rows = append(rows, navigationRow{
			label:  label(task.Name, task.ID, task.ProjectID) + " — " + task.State,
			openID: task.ID,
		})
	}
	for _, hit := range hits {
		var kinds []string
		var openID string
		for _, kind := range hit.Matches {
			switch kind {
			case workspace.Note, workspace.Spec:
				kinds = append(kinds, kind)
				if hit.Type == "docket" && kind == workspace.Note {
					openID = hit.ID
				}
			}
		}
		if len(kinds) == 0 {
			continue // Search also matches titles; this view is content-only.
		}
		text := fmt.Sprintf("%s %s — Matches: %s", hit.Type, label(hit.Name, hit.ID, hit.ProjectID), strings.Join(kinds, ", "))
		if openID == "" {
			text += " (not editable here)"
		}
		rows = append(rows, navigationRow{label: text, openID: openID})
	}
	return rows, nil
}
