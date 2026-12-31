//go:build linux && cgo && gtk4

package main

// #include <stdint.h>
import "C"

import (
	"context"
	"runtime/cgo"
	"strings"
	"time"

	"github.com/0xkhdr/docket/internal/workspace"
)

func labels[T any](items []T, label func(T) string) *C.char {
	values := make([]string, len(items))
	clean := strings.NewReplacer("\n", " ", "\r", " ", "\x00", "�")
	for i, item := range items {
		values[i] = clean.Replace(label(item))
	}
	return C.CString(strings.Join(values, "\n"))
}

//export listProjects
func listProjects(handle C.uintptr_t, result **C.char) *C.char {
	e := cgo.Handle(handle).Value().(*noteEditor)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	items, err := e.store.ListProjects(ctx)
	if err != nil {
		return C.CString(err.Error())
	}
	e.projects = items
	*result = labels(items, func(p workspace.Project) string { return p.Path })
	return nil
}

//export listDockets
func listDockets(handle C.uintptr_t, project C.uint, result **C.char) *C.char {
	e := cgo.Handle(handle).Value().(*noteEditor)
	e.dockets = nil
	if uint64(project) >= uint64(len(e.projects)) {
		return C.CString("Select a project first.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	items, err := e.store.ListDockets(ctx, e.projects[int(project)].ID)
	if err != nil {
		return C.CString(err.Error())
	}
	e.dockets = items
	*result = labels(items, func(d workspace.Docket) string { return d.Title })
	return nil
}

//export searchDockets
func searchDockets(handle C.uintptr_t, query *C.char, result **C.char) *C.char {
	e := cgo.Handle(handle).Value().(*noteEditor)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hits, err := e.store.Search(ctx, C.GoString(query))
	if err != nil {
		return C.CString(err.Error())
	}
	items := make([]workspace.Docket, 0, len(hits))
	seen := make(map[string]bool)
	for _, hit := range hits {
		if !seen[hit.DocketID] {
			seen[hit.DocketID] = true
			items = append(items, workspace.Docket{ID: hit.DocketID, Title: hit.Title})
		}
	}
	e.dockets = items
	*result = labels(items, func(d workspace.Docket) string { return d.Title })
	return nil
}

//export selectDocket
func selectDocket(handle C.uintptr_t, index C.uint) *C.char {
	e := cgo.Handle(handle).Value().(*noteEditor)
	if uint64(index) >= uint64(len(e.dockets)) {
		return C.CString("Select a Docket first.")
	}
	e.id, e.loaded = e.dockets[int(index)].ID, false
	return nil
}
