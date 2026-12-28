# Delivery and release gates

The [product specification](Docket%20-%20Product%20Specification%20and%20Implementation%20Plan.md) defines scope. This file tracks evidence required to advance. A commit can land on the development branch without closing a milestone.

| Gate | Evidence required | Status |
| --- | --- | --- |
| M0 — Foundation | Headless CLI, Wails window on the chosen Linux target, official SDK stdio initialization and read tool in a real client, SQLite/FTS and two-process locking/crash recovery, real Git fixture, recorded architecture decisions. | In progress. Headless help builds and runs on Ubuntu 24.04; support for the desktop and real MCP client is not yet established. |
| M1 — Offline local slice | Create and list project/Docket; save a note or spec; restart and read the same IDs and content through CLI and desktop. Search local titles and current document bodies. Reject stale edits and exercise migration. | Pending M0 |
| M2 — Engineering workflow | Persist requirements, findings, questions, decisions and plan steps; record activity; accept decisions only through a trusted human interface; resume with blockers and next action; back up and restore in a separate directory and rebuild search. | Pending M1 |
| M3 — Git and frameworks | Prove read-only Git and safe resume on dirty, detached and linked worktrees; preserve unusual paths; demonstrate Generic and Laravel classification and branch/evidence links. | Pending M1–M2 |
| M4 — Jira | One supported Jira deployment; read-only import and refresh with dedup, source diffs, review-needed flag, offline behavior and manually publishable drafts. | Pending M2 and tracker contract |
| M5 — MCP | Scoped read by default; opt-in contribution; automated scope, stale revision and denial checks plus a real-client walkthrough. Agents cannot approve, publish or access arbitrary files, commands or credentials. | Pending M2–M4 |
| M6 — Reports | Deterministic, editable Markdown drafts based on attributed evidence. Surface stale, unknown and not-run verification; demonstrate on Laravel and a generic repo. No automatic publication. | Pending M3–M5 |
| M7 — Release | Demonstrate the complete workflow on a real task, confirm backup/recovery and trust boundaries, and install verified packages on the supported Linux platform. Complete the specification's acceptance checklist and license review. | Pending M1–M6 |

Ubuntu 24.04 is the first validation candidate, not a support claim. Confirm the first MCP client before M0 exit, the Jira deployment before M4, and licensing and distribution before release. Hosting metadata must not block local Git or report drafts. Jira write access and automatic publication are out of MVP scope.

The Git fixture in `internal/git` exercises Git 2.43.0 on Ubuntu 24.04: NUL-delimited status and worktree output preserve spaces, non-ASCII characters and embedded newlines. It covers a dirty main branch and a detached linked worktree. This validates the output format, not a production Git adapter.

The [storage spike](../spikes/storage/README.md) supports using immutable Markdown for bodies, SQLite for revision pointers and metadata, and a bounded cross-process lock for cooperative writes. `make check-storage` reproduces the FTS, contention, and process-kill recovery checks. This does not validate power-loss durability or backup/restore; the spike is not the product workspace format.

## Open M0 compatibility checks

- **Desktop:** Wails v3.0.0 could not compile on the Ubuntu 24.04 host. The default backend lacks `gtk4` and `webkitgtk-6.0` pkg-config metadata; the alternate `gtk3` backend lacks `webkit2gtk-4.1` metadata. Provision the default backend in a suitable desktop environment first, then build and launch a minimal window. Keep the headless build independent either way.
- **MCP:** A temporary official Go SDK v1.9.1 server built and responded over stdio to `initialize`, `tools/list` and `tools/call` (protocol `2025-06-18`). This manual protocol probe is not a regression test or real-client validation. Use a selected client with a temporary configuration and nonsensitive probe data before finalizing the pin.

For each stage, record the commands and end-to-end workflows actually exercised, and identify any unchecked acceptance criteria. Data loss, privilege-boundary failures, secret exposure and reports that misstate verification block a release.
