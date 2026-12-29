# Release validation record

This is a development branch, not a release candidate. Record the exact
platform, artifact, and workflow for each manual check.

| Check | Current evidence | Required before a release |
| --- | --- | --- |
| Offline CLI | `make check-headless` uses independent processes for project, Docket, notes, stale writes, engineering workflow, backup/restore and draft output. | Install the packaged binary into a clean supported environment and repeat. |
| Graphical interface | GTK4 and GTK3 builds and shared-state service tests pass. Native GTK4/WebKitGTK does not finish loading a static page in the Pantheon Wayland desktop session. The first Ubuntu 24.04 Xvfb CI run failed earlier: `bwrap` could not set up its UID map, and WebKit's D-Bus proxy did not launch. | Qualify a graphical runner that supports WebKit's sandbox, then complete the desktop walkthrough. The hosted CI result does not qualify desktop rendering or diagnose the laptop. |
| Jira | TLS fixtures cover the read-only adapter. Workspace tests cover deduplication, immutable snapshots, refresh and review. | Confirm Jira deployment; run import and repeat refresh with a real non-sensitive issue and read-only credentials. Verify no external write. |
| Codex | Codex CLI 0.179.0 invoked the project-scoped `list_dockets` tool over stdio on a synthetic workspace. | Complete an integrated task walkthrough with scoped context and review every requested permission. |
| Recovery | Product rollback and competing processes are tested; the storage spike tests forced process exits. | Validate packaged recovery and restore on the supported filesystem. Do not treat process-kill testing as power-loss qualification. |
| Delivery drafts | CLI and renderer tests show deterministic drafts without implying unrecorded verification. | Compare drafts with one real task and a second repository profile; keep unknown results explicit. |
| Distribution | Development-stage commits are pushed; no public release has been authorized. | Confirm license and distribution policy, run artifact verification, then obtain explicit approval before public release. |

Never use a production credential or confidential issue as a test fixture.
Do not weaken app or OS sandbox settings to make a release check pass.

## Manual engineering walkthrough

On Ubuntu 24.04 amd64 at `8d9e715`, the validation task was to check Docket's
manual verification reporting against the Docket repository itself. Using a
fresh workspace, we manually created the Docket, added a requirement and ordered
plan step, saved a note, and confirmed that `resume` selected the active step.
We ran `make check build`, `make check-headless`, and `make check-storage`, then
recorded the actual result against the tested commit and requirement version.
The MR draft labeled it as a reported pass at the current revision. Backing up
and restoring into a separate directory preserved the evidence and produced
identical draft text. No Jira, Codex turn, or desktop was involved in this run.
This does not cover the real Laravel task or graphical acceptance.

The Linux amd64 headless archive built from `4fdec01` passed its SHA-256
sidecar check. The extracted binary passed `--help`, `tests/headless_documents.py`,
and `tests/headless_decisions.py`, including the offline evidence-and-restore
workflow. This smoke test ran on the build host, not a clean installation host.

The routine Ubuntu 24.04 `headless-archive` CI job now verifies the archive
checksum and exercises the extracted binary. The `headless_mcp.py` check
starts its actual stdio server and checks tool discovery, a scoped resource,
and the resume prompt without contacting a model provider.
