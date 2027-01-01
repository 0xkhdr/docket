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
self-reported, not authenticated. Register a trusted local worktree with
`git register OWNER WORKTREE`; `git observe OWNER` refreshes the local sample.
`evidence link TASK EVIDENCE REQUIREMENT LAST_OBSERVED_HEAD` binds a manual
claim to an immutable requirement and the sampled commit. `evidence links
TASK` compares it with the last successful sample, not live Git. A matching
commit is not verification. Archive hides a completed task from the default
list without removing its content or search results.

`draft TASK [EVIDENCE_ID ...]` previews an MR/PR draft. To keep an editable
copy, use `report generate --expected 0 TASK mrpr [EVIDENCE_ID ...]`, then
`report show TASK mrpr` to read or redirect its Markdown. Save edits with
`report save --expected N TASK mrpr FILE`. The JSON output includes generation
provenance; edits preserve it. MR/PR drafts only use explicitly selected
claims and do not yet pull Git freshness annotations into the rendered body.
For standup, pass `standup FROM UNTIL TIMEZONE` instead of `mrpr` and evidence
IDs. Endpoints are RFC3339 and standup includes manual evidence recorded
within that half-open window; it does not infer activity from plan state.
Nothing publishes automatically.

`mcp serve --project ID` starts a read-only stdio session. An explicitly
authorized client may launch it with `--contributor codex-local` to add only
the `save_docket_note` tool. The configured label is attribution, not
authentication. The task must belong to that project. Pass the loaded note
revision (or zero for a new note) and a request ID unique to the intended
write; retry only with identical input. Starting Docket MCP does not contact a
model provider, but using a Codex turn can send tool content to that provider.

`jira import PROJECT https://TENANT.atlassian.net ISSUE` and `jira refresh
TASK` make explicit read-only Jira Cloud requests. Supply `DOCKET_JIRA_EMAIL`
and `DOCKET_JIRA_TOKEN` in the local process environment, never in chat or
command-line arguments. `jira show TASK` reads the last cached source without
credentials or network. A failed fetch marks that cache stale; it does not
delete the task or replace its local title or Markdown. Live Jira is deferred.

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
