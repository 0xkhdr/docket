# Native GTK4 note editor

Build on Linux with Go, cgo, a C compiler, `pkg-config`, and GTK 4.10+ development
headers (Ubuntu: `build-essential pkg-config libgtk-4-dev`):

```sh
CGO_ENABLED=1 go build -tags gtk -o docket-gtk ./cmd/docket-gtk
./docket-gtk -workspace /path/to/workspace -docket DOCKET_ID
```

Use an existing Docket ID from the same workspace as the CLI. This opens the
current note revision, or a blank editor if there is no saved note. The app
uses plain Markdown text, native GTK editing/undo, and Ctrl+S to save. Use
Tab to move between controls, Alt+I to focus the ID field, and Enter there
to open a different Docket.

Saving uses the revision that was loaded, not the latest revision on disk.
If another writer saves first, the editor displays the conflict and keeps
your text. Copy the changes you want to keep, choose **Discard / Reload**
and confirm, then reconcile your edits with the newly loaded version. There
is no automatic merge or overwrite. Closing or switching Dockets with edits
also requires explicit discard; cancel to keep editing. If the target cannot
be loaded, the current note and unsaved text stay in place.

## Picker and search integration

The ID field is the integration point for the explicit-ID slice, not a
replacement for a picker. A picker needs workspace-backed Docket listing
(stable Docket ID, display name, and project identity). Content search needs
workspace-backed results with stable owner ID, owner type, and document kind
so the UI can distinguish an editable Docket note from a project document or
spec; snippets can be displayed without making search results the source of
the note body. Route a selected Docket ID through the same guarded open path
as the ID field. Keep the loaded revision and draft in the controller rather
than in search results or GTK widgets. This slice does not call a CLI
subprocess or query SQLite directly.

## Host checks (not release qualification)

```sh
go test -race ./cmd/docket-gtk
CGO_ENABLED=1 go test -race -tags gtk ./cmd/docket-gtk
CGO_ENABLED=1 go build -tags gtk -o docket-gtk ./cmd/docket-gtk
```

The tests use a real workspace and separate store handles. The GTK-tagged
test command also compiles and links the adapter but does not open a display.
Packaging and the installed Ubuntu 24.04 KVM walkthrough are separate
release gates in [the rebuild plan](rebuild.md).
