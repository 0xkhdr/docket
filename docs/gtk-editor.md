# Native GTK4 note editor

Build on Linux with Go, cgo, a C compiler, `pkg-config`, and GTK 4.10+ development
headers (Ubuntu: `build-essential pkg-config libgtk-4-dev`):

```sh
CGO_ENABLED=1 go build -tags gtk -o docket-gtk ./cmd/docket-gtk
./docket-gtk -workspace /path/to/workspace
# Or go straight to a known Docket:
./docket-gtk -workspace /path/to/workspace -docket DOCKET_ID
```

**Browse Dockets** refreshes the picker from the workspace. Rows show Docket
name, ID, project, and state, including archived Dockets. Select a row to open
its current note, or a blank editor if it has no saved note. The app uses plain
Markdown text, native GTK editing/undo, and Ctrl+S to save. Use Tab to move
between controls, Alt+I to focus the ID field, and Enter there to open by ID.

Enter a phrase in **Literal content search** and press Enter or **Search**.
Search matches case-insensitive literal substrings in current saved Markdown;
it does not match title-only hits, old revisions, or unsaved drafts. Results
show the owner and matching document kinds. A Docket note match opens the note
through the same guarded path as the picker and ID field. Project documents and
Docket spec-only matches are informational; they do not open the note editor.

Saving uses the revision that was loaded, not the latest revision on disk.
If another writer saves first, the editor displays the conflict and keeps
your text. Copy the changes you want to keep, choose **Discard / Reload**
and confirm, then reconcile your edits with the newly loaded version. There
is no automatic merge or overwrite. Closing or switching Dockets with edits
also requires explicit discard; cancel to keep editing. If the target cannot
be loaded, the current note and unsaved text stay in place.

## Clean guest walkthrough (not run here)

On a Linux amd64 build host, run `./scripts/package-linux-amd64.sh` **after**
the changes are integrated into the commit to be tested. The script packages
`HEAD`, not working changes. Transfer both archives and `SHA256SUMS` from that
one build to a clean Ubuntu 24.04 Desktop amd64 KVM guest with its stock GTK4
runtime and security settings. In the interactive graphical session:

1. Run `sha256sum -c SHA256SUMS` in the artifact directory. Extract both
   archives with `tar -xzf ARCHIVE` and check their `BUILD-INFO.txt` files for
   matching source commits. Record the guest image, GTK runtime version,
   display backend, and checksums.
2. Use the packaged CLI to create a fresh workspace and seed one note:

   ```sh
   WS=$(mktemp -d)
   ./cli/docket --workspace "$WS" init
   ./cli/docket --workspace "$WS" project create "Guest project"
   # Set PROJECT_ID to the project ID printed above.
   ./cli/docket --workspace "$WS" task create "$PROJECT_ID" "Guest Docket"
   # Set DOCKET_ID to the task ID printed above.
   printf '%s\n' 'Seed [guest].*' |
     ./cli/docket --workspace "$WS" note save --expected 0 "$DOCKET_ID" -
   ./gtk4/docket-gtk -workspace "$WS"
   ```

3. Check the picker displays the Docket and its project. Search for
   `[guest].*` and open the matching note. Append `Desktop saved` on its own
   line and save. Check with
   `./cli/docket --workspace "$WS" --json note show "$DOCKET_ID"` that the
   committed text includes both lines at revision 2.
4. Close the editor and relaunch with
   `./gtk4/docket-gtk -workspace "$WS" -docket "$DOCKET_ID"`. Verify that the
   saved text and revision 2 reopen. Append `Unsaved desktop draft` without
   saving. With the editor still open, write a competing CLI revision:

   ```sh
   printf '%s\n' 'CLI revision three' |
     ./cli/docket --workspace "$WS" note save --expected 2 "$DOCKET_ID" -
   ```

5. Try saving in GTK. Verify that it reports a conflict and still shows
   `Unsaved desktop draft`. Run the CLI `--json note show` command again and
   verify that revision 3 still contains only `CLI revision three`. Then choose
   **Discard / Reload**, confirm, and verify the editor shows that committed
   text at revision 3. Record the exact texts and revisions observed.

## Host checks (not release qualification)

```sh
go test -race ./cmd/docket-gtk
CGO_ENABLED=1 go test -race -tags gtk ./cmd/docket-gtk
CGO_ENABLED=1 go build -tags gtk -o docket-gtk ./cmd/docket-gtk
```

The tests use a real workspace and separate store handles. They cover picker
identity, literal content search and eligible result types, and guarded
navigation and save conflicts. The GTK-tagged test command also compiles and
links the adapter but does not open a display.
Packaging and the installed Ubuntu 24.04 KVM walkthrough are separate
release gates in [the rebuild plan](rebuild.md).
