//go:build gtk && cgo && linux

package main

/*
#cgo pkg-config: gtk4
#include "ui.h"
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/cgo"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/0xkhdr/docket/internal/workspace"
)

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "docket-gtk:", err)
		os.Exit(1)
	}
}

func run() (err error) {
	path := flag.String("workspace", "", "workspace directory")
	id := flag.String("docket", "", "initial Docket ID")
	flag.Parse()
	if *path == "" || flag.NArg() != 0 {
		return errors.New("usage: docket-gtk -workspace DIR [-docket ID]")
	}
	ctx := context.Background()
	store, err := workspace.Open(ctx, *path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	e := &editor{store: store}
	if *id != "" {
		if err := e.open(ctx, *id, false); err != nil {
			return fmt.Errorf("open Docket %q: %w", *id, err)
		}
	}
	h := cgo.NewHandle(&gtkSession{editor: e, navigation: store})
	defer h.Delete()
	if code := C.docket_run(C.uintptr_t(h)); code != 0 {
		return fmt.Errorf("GTK exited with status %d", code)
	}
	return nil
}

type gtkSession struct {
	editor     *editor
	navigation navigationStore
}

func showNavigation(ctx context.Context, ui *C.DocketUI, store navigationStore, query *string) {
	rows, err := navigationRows(ctx, store, query)
	C.docket_clear_rows(ui)
	msg := fmt.Sprintf("%d Dockets", len(rows))
	if query != nil {
		msg = fmt.Sprintf("%d content results for %q", len(rows), *query)
	}
	if err != nil {
		msg = err.Error()
	}
	for _, row := range rows {
		cText(row.label, func(label *C.char) {
			cText(row.openID, func(id *C.char) { C.docket_add_row(ui, label, id) })
		})
	}
	cText(msg, func(p *C.char) { C.docket_navigation_status(ui, p) })
}

func cText(s string, use func(*C.char)) {
	p := C.CString(strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "�"))
	defer C.free(unsafe.Pointer(p))
	use(p)
}

func render(ui *C.DocketUI, e *editor) {
	cText(e.docket.Name+" — Docket", func(p *C.char) { C.docket_title(ui, p) })
	cText(e.docket.ID, func(p *C.char) { C.docket_id(ui, p) })
	cText(e.draft, func(p *C.char) { C.docket_body(ui, p) })
	C.docket_enable_note(ui)
}

func status(ui *C.DocketUI, e *editor, err error) {
	msg := fmt.Sprintf("Revision %d", e.base.Revision)
	if e.base.Revision == 0 {
		msg = "No saved note"
	}
	if e.docket.ID == "" {
		msg = "Open a Docket to edit its note"
	}
	if e.dirty() {
		msg += " · Unsaved edits"
	}
	if err != nil {
		msg += " · " + err.Error()
	}
	if e.conflict != nil {
		if !errors.Is(err, workspace.ErrConflict) {
			msg += " · " + e.conflict.Error()
		}
		msg += " · Copy any edits you want to keep, then use Discard / Reload."
	}
	cText(msg, func(p *C.char) { C.docket_status(ui, p) })
}

//export docketAction
func docketAction(handle C.uintptr_t, ui *C.DocketUI, action C.int, text *C.char, confirmed C.int) C.int {
	session := cgo.Handle(handle).Value().(*gtkSession)
	e := session.editor
	ctx := context.Background()
	var err error
	switch action {
	case C.DOCKET_INIT:
		if e.docket.ID != "" {
			render(ui, e)
		}
		showNavigation(ctx, ui, session.navigation, nil)
	case C.DOCKET_BROWSE:
		showNavigation(ctx, ui, session.navigation, nil)
		return 0
	case C.DOCKET_SEARCH:
		query := C.GoString(text)
		showNavigation(ctx, ui, session.navigation, &query)
		return 0
	case C.DOCKET_EDIT:
		e.draft = C.GoString(text)
	case C.DOCKET_SAVE:
		if len(e.draft) > workspace.MaxDocumentBytes || !utf8.ValidString(e.draft) {
			err = fmt.Errorf("notes must be UTF-8 and at most %d bytes", workspace.MaxDocumentBytes)
		} else {
			err = e.save(ctx)
		}
	case C.DOCKET_OPEN, C.DOCKET_RELOAD:
		id := e.docket.ID
		if action == C.DOCKET_OPEN {
			id = strings.TrimSpace(C.GoString(text))
			if id != "" && id == e.docket.ID {
				return 0
			}
		}
		err = e.open(ctx, id, confirmed != 0)
		if errors.Is(err, errUnsaved) {
			return 1
		}
		if err == nil {
			render(ui, e)
		} else {
			err = fmt.Errorf("could not open Docket %q: %w", id, err)
		}
	case C.DOCKET_CLOSE:
		if e.checkDiscard(confirmed != 0) != nil {
			return 1
		}
	}
	status(ui, e, err)
	return 0
}
