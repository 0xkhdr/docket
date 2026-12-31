//go:build linux && cgo && gtk4

// docket-gtk is a qualification prototype, not the released desktop app.
package main

/*
#cgo pkg-config: gtk4
#include <stdint.h>
int run_editor(uintptr_t handle);
*/
import "C"

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/cgo"
	"time"

	"github.com/0xkhdr/docket/internal/workspace"
)

func main() {
	runtime.LockOSThread()
	dir := flag.String("workspace", "", "existing workspace directory")
	id := flag.String("docket", "", "optional Docket ID to open directly")
	flag.Parse()
	if *dir == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*dir, *id); err != nil {
		fmt.Fprintln(os.Stderr, "docket-gtk:", err)
		os.Exit(1)
	}
}

func run(dir, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store, err := workspace.OpenExisting(ctx, dir)
	if err != nil {
		return err
	}
	defer store.Close()
	if id != "" {
		if _, err := store.Show(ctx, id); err != nil {
			return err
		}
	}
	handle := cgo.NewHandle(&noteEditor{store: store, id: id})
	defer handle.Delete()
	if status := C.run_editor(C.uintptr_t(handle)); status != 0 {
		return fmt.Errorf("GTK application exited with status %d", status)
	}
	return nil
}

//export loadNote
func loadNote(handle C.uintptr_t, body **C.char) *C.char {
	editor := cgo.Handle(handle).Value().(*noteEditor)
	if editor.id == "" {
		return C.CString("Choose a project and open a Docket.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	text, err := editor.load(ctx)
	if err != nil {
		return C.CString(err.Error())
	}
	*body = C.CString(text)
	return C.CString(fmt.Sprintf("Loaded revision %d.", editor.revision))
}

//export saveNote
func saveNote(handle C.uintptr_t, body *C.char, saved *C.int) *C.char {
	editor := cgo.Handle(handle).Value().(*noteEditor)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := editor.save(ctx, C.GoString(body)); err != nil {
		return C.CString(err.Error() + " Draft kept.")
	}
	*saved = 1
	return C.CString(fmt.Sprintf("Saved revision %d.", editor.revision))
}
