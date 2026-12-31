# Stage 2 local CLI

Build with `go build -o ./docket ./cmd/docket`, then see `./docket help`.
Put `--workspace` and `--json` before the command. Initialize a workspace
with `init` before using it; `restore` instead requires a new destination.
Without `--workspace`, the CLI uses `$XDG_DATA_HOME/docket` if
`XDG_DATA_HOME` is absolute, otherwise `$HOME/.local/share/docket`.

Example (substitute the IDs printed by create):

```sh
docket --workspace /path/to/work init
docket --workspace /path/to/work project create "Release checklist"
docket --workspace /path/to/work task create PROJECT_ID "Review local release notes"
docket --workspace /path/to/work note save --expected 0 TASK_ID note.md
docket --workspace /path/to/work resume TASK_ID
```

Edit a copy of the Markdown and save with the revision returned by
`--json note show` or `--json spec show`. An intervening save returns a conflict
with the expected and current revision numbers; reload and reconcile before
retrying. A historical revision can be read but is never searched as current.

`--json` emits one success value or one `{"error":{"code":"...","message":"..."}}`
object on stdout. Conflict adds `expected` and `current`. Branch on the code,
not the message. Exit statuses: `0` success, `2` usage/invalid input, `3`
revision conflict, `4` not found, `1` other errors. Without `--json`, errors go
to stderr; Markdown reads and drafts are raw Markdown.

Plan completion, task completion, and archiving do not generate evidence.
Manual evidence requires a source, outcome and description; the source is
self-reported, not authenticated. Drafts remain on stdout (redirect to a local
file if desired), and report only explicitly selected evidence. Requirements
are immutable lightweight entries; linking claims to requirement and commit
revisions is deferred. Archive hides a completed task from the default list
without removing its content or search results.

Backup writes to a new directory; restore copies it to another new directory.
Use `verify` to check committed Markdown and SQLite and report recoverable
unreferenced files. Stage 1 workspaces migrate on opening; Stage 1 backup
bundles can still be restored. The bundle format remains unchanged.

## Acceptance

After building, run the synthetic walkthrough:

```sh
./scripts/acceptance/offline.sh ./docket
```

This exercises real CLI processes and disk persistence, but its evidence is a
fixture, not a real task. For the real-task gate, bring Markdown for a real
non-sensitive local task and run the same script interactively:

```sh
./scripts/acceptance/offline.sh ./docket --real \
  "Actual task title" "Actual requirement" "Actual manual plan step" note.md spec.md
```

Perform the local activity at the operator checkpoint, record what actually
happened (do not guess an outcome), and inspect the draft before approving it.
The script compares the restored task and draft with the originals and cleans
up its temporary workspace.

To qualify as network-disabled, run the real-task command in a disconnected
guest or an approved network namespace (for example, prepend
`unshare --user --map-root-user --net --` if supported). Record the isolation
method and real-task result separately. The script never claims that the host
network was disabled; Go's `GOPROXY=off` is likewise not proof of isolation.
