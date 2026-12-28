# Docket desktop (Linux, M1)

This Wails module is separate from the headless CLI. It uses the same local
workspace service and on-disk format. Choose a workspace with `--workspace DIR`;
no workspace is opened implicitly. The selected path is shown in the window.

On Ubuntu 24.04, the default build uses the GTK4 and WebKitGTK 6.0 development
libraries (`gtk4` and `webkitgtk-6.0` in `pkg-config`). The optional `gtk3` tag
uses GTK3 and WebKitGTK 4.1 (`gtk+-3.0`, `webkit2gtk-4.1`). From the repository root:

```sh
(cd cmd/docket-desktop && go test -mod=readonly -tags production ./...)
(cd cmd/docket-desktop && go build -mod=readonly -tags production -o ../../docket-desktop .)
CGO_ENABLED=0 go build -mod=readonly -o docket ./cmd/docket
```

To try the GTK3 alternative, replace `-tags production` with
`-tags production,gtk3` in the desktop commands. Neither build needs a Node
toolchain: the app embeds its HTML, JavaScript and CSS.

## Check desktop and CLI interoperability

In a terminal in the graphical session, choose a disposable workspace and
create a project directory:

```sh
demo="$(mktemp -d)"
mkdir "$demo/project"
printf 'Project directory: %s\n' "$demo/project"
./docket-desktop --workspace "$demo/workspace"
```

1. Add the printed project directory. Create a Docket, open its note and type
   `desktop demo marker`. Save the note and confirm revision 1. Open and save a
   spec the same way. Search for `desktop demo marker` and open the matching note.
2. Close and reopen the desktop with the same path. Confirm the Docket, note and
   spec are still there. Leave the note open at revision 1.
3. In another terminal, set `demo` to the same temporary directory printed in
   the project path (without `/project`). Use the IDs from the list commands to
   set `project_id` and `docket_id` before running the following commands that
   reference them:

   ```sh
   ./docket --workspace "$demo/workspace" project list
   ./docket --workspace "$demo/workspace" list --project "$project_id"
   ./docket --workspace "$demo/workspace" document read "$docket_id" note
   printf 'CLI update\n' | ./docket --workspace "$demo/workspace" \
     document save "$docket_id" note --expected 1
   ```

4. Edit the still-open desktop note and save. The stale write must be rejected
   and the editor must retain the draft. Copy the draft if you want to keep it,
   then discard and reload to see revision 2 and `CLI update`.

The Linux `docket-webview-load-finished` message indicates that WebKit reported
a load event, not that the UI or its bindings have been exercised. Don't count
a white window as a successful check. See the [Linux probe notes](../../docs/delivery.md#repeat-the-linux-desktop-probe)
for the known WebKit loading issue.
