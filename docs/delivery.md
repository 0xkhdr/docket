# Delivery and release gates

The [product specification](Docket%20-%20Product%20Specification%20and%20Implementation%20Plan.md) defines scope. This file tracks evidence required to advance. A commit can land on the development branch without closing a milestone.

| Gate | Evidence required | Status |
| --- | --- | --- |
| M0 — Foundation | Headless CLI, Wails window on the chosen Linux target, official SDK stdio initialization and read tool in a real client, SQLite/FTS and two-process locking/crash recovery, real Git fixture, recorded architecture decisions. | In progress. Headless help builds and runs on Ubuntu 24.04; support for the desktop and real MCP client is not yet established. |
| M1 — Offline local slice | Create and list project/Docket; save a note or spec; restart and read the same IDs and content through CLI and desktop. Search local titles and current document bodies. Reject stale edits and exercise migration. | Headless acceptance passes. The desktop module builds and its shared-storage tests pass with GTK4 and GTK3. The graphical walkthrough remains blocked. |
| M2 — Engineering workflow | Persist requirements, findings, questions, decisions and plan steps; record activity; accept decisions only through a trusted human interface; resume with blockers and next action; back up and restore in a separate directory and rebuild search. | Headless engineering records, decision approval, resume, activity and separate-directory restore pass. Search scans canonical content and has no index to rebuild. M1 desktop validation remains open. |
| M3 — Git and frameworks | Prove read-only Git and safe resume on dirty, detached and linked worktrees; preserve unusual paths; demonstrate Generic and Laravel classification and branch/evidence links. | CLI acceptance covers dirty and detached linked worktrees, unchanged Git index, and stable saved branch association. An [upstream Laravel walkthrough](laravel-validation.md) passed its targeted feature test. |
| M4 — Jira | One supported Jira deployment; read-only import and refresh with dedup, source diffs, review-needed flag, offline behavior and manually publishable drafts. | Cloud adapter tested against fixtures. Offline diff and manual draft are available. Live validation is deferred until credentials are available; it is not a dependency of manual tasks. |
| M5 — MCP | Scoped read by default; opt-in contribution; automated scope, stale revision and denial checks plus a real-client walkthrough. Agents cannot approve, publish or access arbitrary files, commands or credentials. | Codex CLI read and note contribution verified on synthetic workspaces. Resources and prompts pass SDK tests; a real-task client walkthrough remains open. |
| M6 — Reports | Deterministic, editable Markdown drafts based on attributed evidence. Surface stale, unknown and not-run verification; demonstrate on Laravel and a generic repo. No automatic publication. | Headless MR and standup drafts pass. Manual evidence persists through restore and the MR draft flags stale commit or requirement versions. Real walkthroughs remain open. |
| M7 — Release | Demonstrate the complete workflow on a real task, confirm backup/recovery and trust boundaries, and install verified packages on the supported Linux platform. Complete the specification's acceptance checklist and license review. | Pending M1–M6 |

Ubuntu 24.04 is the first validation candidate, not a support claim. Confirm the first MCP client before M0 exit, the Jira deployment before M4, and licensing and distribution before release. Hosting metadata must not block local Git or report drafts. Jira write access and automatic publication are out of MVP scope.

The Git fixture in `internal/git` exercises Git 2.43.0 on Ubuntu 24.04: NUL-delimited status and worktree output preserve spaces, non-ASCII characters and embedded newlines. It covers a dirty main branch and a detached linked worktree. This validates the output format, not a production Git adapter.

The [storage spike](../spikes/storage/README.md) supports using immutable Markdown for bodies, SQLite for revision pointers and metadata, and a bounded cross-process lock for cooperative writes. `make check-storage` reproduces the FTS, contention, and process-kill recovery checks. This does not validate power-loss durability or backup/restore; the spike is not the product workspace format.

## Open M0 compatibility checks

- **Desktop:** Wails v3.0.0 compiles on the Ubuntu 24.04 host with GTK 4.14.5 and WebKitGTK 2.52.6. Launching from the agent terminal with `GDK_BACKEND=x11` exposed the native window to `xdotool`, but the WebKit load-finished marker was not observed. Run the [desktop probe](#repeat-the-linux-desktop-probe) directly in the logged-in desktop session to distinguish environment limitations from a runtime issue.
- **MCP:** Codex CLI 0.179.0 successfully discovered and invoked the synthetic `docket_probe` tool over stdio against the official Go SDK v1.9.1. The `item.completed` MCP event contained `structured_content.status: docket-stdio-ok`. This qualifies the M0 tool-call path; it does not validate product resources, prompts, or workspace authorization.

### Repeat the Codex CLI smoke test

Run from the repository root with an authenticated Codex CLI. This starts a model turn with a synthetic prompt and tool response, not workspace content. It uses ephemeral configuration, a read-only sandbox, and grants invocation approval only for the probe server, which exposes one fixed-result tool.

```sh
go build -o bin/docket-mcp-probe ./cmd/docket-mcp-probe
probe="$PWD/bin/docket-mcp-probe"
scratch="$(mktemp -d)"
codex exec --ephemeral --ignore-user-config --ignore-rules --no-subagents \
  --sandbox read-only --skip-git-repo-check --cd "$scratch" \
  -c "mcp_servers.docket_probe.command=\"$probe\"" \
  -c 'mcp_servers.docket_probe.required=true' \
  -c 'mcp_servers.docket_probe.enabled_tools=["docket_probe"]' \
  -c 'mcp_servers.docket_probe.default_tools_approval_mode="approve"' \
  --json 'Call the docket_probe MCP tool once. Do not use shell or read files. Return its status verbatim.'
```

Check the completed `mcp_tool_call` JSON event, not just the final answer or exit code. Without the probe-specific approval setting, noninteractive Codex can exit successfully even when it cancels the call for lack of interactive approval. Do not carry this approval setting over to contributor tools.

### Repeat the Linux desktop probe

On Ubuntu 24.04, install `libgtk-4-dev` and `libwebkitgtk-6.0-dev`. From the repository root, in a terminal in the logged-in graphical session:

```sh
mkdir -p bin
(cd spikes/desktop && go build -mod=readonly -tags production -o ../../bin/docket-desktop-probe .)
./bin/docket-desktop-probe
```

Look for “Embedded page loaded.” in the window and `docket-webview-load-finished` in the terminal. Close the window normally. The probe does not use workspace data. This spike is a separate Go module so the headless build still requires no desktop dependencies.

If the Wails window is white, compare with a native WebKitGTK probe in the same graphical terminal. This removes Wails from the page-load path without changing graphics settings or disabling sandboxing:

```sh
mkdir -p bin
cc spikes/desktop/native/webkit-probe.c -o bin/docket-native-webkit-probe \
  $(pkg-config --cflags --libs gtk4 webkitgtk-6.0)
./bin/docket-native-webkit-probe
```

The probe exits after eight seconds or when closed. Look for “Native WebKit loaded” in the window and `native-webkit-load-finished` in the terminal. The Wails probe showed a white window in the logged-in desktop session. The native probe failed to complete a load in both the logged-in desktop and agent sessions, including a 60-second agent run. This reproduces the failure without Wails but does not establish the root cause. The next comparison is Wails's supported GTK3/WebKitGTK 4.1 backend on the same machine, without weakening WebKit sandboxing or changing system graphics settings.

The alternate backend builds with GTK 3.24.41 and WebKitGTK 4.1 version 2.52.6. The agent-terminal run did not emit `docket-webview-load-finished` in 12 seconds. For a comparison in the logged-in graphical session:

```sh
(cd spikes/desktop && go build -mod=readonly -tags production,gtk3 -o ../../bin/docket-desktop-gtk3 .)
./bin/docket-desktop-gtk3
```

For each stage, record the commands and end-to-end workflows actually exercised, and identify any unchecked acceptance criteria. Data loss, privilege-boundary failures, secret exposure and reports that misstate verification block a release.

See [engineering workflow delivery sequence](engineering-workflow.md) for the M2 implementation order and approval boundary.
See [release validation record](validation.md) for manual checks and environment requirements.
See [desktop architecture and qualification](desktop-qualification.md) for the reproducible environment and shell replacement criteria.

The next acceptance walkthrough starts with `docket create`, not an imported
issue. It must run without Jira configuration or network access: create a task,
record requirements and a plan, resume, record verification evidence, generate a
draft, and restore the workspace. Continue the separate desktop CI check in
parallel. Deferring live Jira validation does not mark the integration accepted.
