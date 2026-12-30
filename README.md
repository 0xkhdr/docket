README.md
# Docket

Docket source is licensed under [Apache-2.0](LICENSE). Third-party dependencies
remain under their respective licenses.

Docket is a Linux-first, local workspace for engineering tasks, decisions, and evidence. It is not an issue tracker, and the local workflow will not require an AI provider.

See the [product specification and implementation plan](docs/Docket%20-%20Product%20Specification%20and%20Implementation%20Plan.md) for scope, milestones, and release acceptance criteria.
See [delivery and release gates](docs/delivery.md) for current validation status.

## Development

The initial headless build uses the Go toolchain in `go.mod`. It does not require desktop libraries.

```sh
make check build
./bin/docket --help
```

The headless workspace can register a local directory and create and reopen a Docket. Use the JSON `id` returned by each creation command:

```sh
./bin/docket --workspace ./my-workspace project add --path /path/to/project
./bin/docket --workspace ./my-workspace create --project PROJECT_ID --title "First Docket"
./bin/docket --workspace ./my-workspace show DOCKET_ID
printf '# First note\n' | ./bin/docket --workspace ./my-workspace document save DOCKET_ID note --expected 0
./bin/docket --workspace ./my-workspace document read DOCKET_ID note
```

The same commands support `spec` documents. Use the last read revision for an edit; exit code `4` means the revision has changed and the edit was not applied. `make check-headless` exercises the workflow across CLI processes, including competing saves.

Use `project list`, `list --project PROJECT_ID`, and `search 'query'` with the same workspace flag. Search checks titles and current documents for case-insensitive literal matches; it scans local content without an index.

Use `stage`, `flags`, `archive`, and `unarchive` with the current Docket
version from `show`. Archive hides the Docket from ordinary lists and search
without deleting its history. Use `--archived` to browse archived Dockets.

`git status PROJECT_ID` reports local Git branch or detached state and changed
paths for a registered project. It requires system Git and a supported local
worktree; it does not contact remotes or change the repository. The output is
an observation, not verification that a Docket is complete.

`document recoverable` lists workspace-relative Markdown files left by interrupted saves. It never deletes or promotes them. Staged files may be incomplete; inspect them before saving recovered text as a new revision.
See [local workspace storage](docs/storage.md) for the write, recovery, and authority rules.

Propose and revise decisions with `decision propose` and `decision revise`. Use
`decision show` to get the current version and `decision accept` with that version
from an interactive terminal. The confirmation names the exact revision; accepted
content cannot be revised.

Record a check you ran and compare it against the commit you are reporting on:

```sh
./bin/docket --workspace ./my-workspace evidence add DOCKET_ID \
  --description 'Ran the offline workflow' --outcome passed --commit FULL_COMMIT_ID
./bin/docket --workspace ./my-workspace evidence list DOCKET_ID
./bin/docket --workspace ./my-workspace mr draft DOCKET_ID --commit FULL_COMMIT_ID
```

To associate the result with a requirement, add `--requirement REQUIREMENT_ID`
and `--expected REQUIREMENT_VERSION`. Reports distinguish stale evidence from
evidence at the selected revision. Docket records your report; it does not execute
the check or independently verify the result.

Add `--markdown` to `mr draft` or `standup` to emit editable Markdown on
stdout instead of JSON. Docket does not publish either draft.

`docket --workspace DIR export DOCKET_ID` prints a shareable Markdown export
of the Docket's current note and specification. Review the content before
sharing it. Use `backup` instead when you need a restorable copy of history.

```sh
./bin/docket --workspace ./my-workspace backup ./workspace-backup
./bin/docket --workspace ./restored-workspace restore ./workspace-backup
```

Backup and restore require a new destination directory and never overwrite one.
Wait for success before using a destination. A failure or interruption can leave
an incomplete directory; retry with a new path. A snapshot includes committed history, not uncommitted recovery files
or workspace configuration; treat it as private.

The [desktop build and walkthrough](cmd/docket-desktop/README.md) use the same
workspace as the CLI. Both Linux backends build, but the graphical walkthrough
is still blocked by the WebKit page-load issue on the validation machine.
This is not a release.
