# Docket rebuild plan

`docket/rebuild` starts from `main` (`d3a631b`). The implementation reference
stays at `a855d40`; use it for product intent, test ideas, and failure reports,
not as an implementation base. The [product specification at the pinned
reference](https://github.com/0xkhdr/docket/blob/a855d40da100d9d407532b7e010dce4f9b79a11b/docs/Docket%20-%20Product%20Specification%20and%20Implementation%20Plan.md)
is the baseline. To read it offline from a clone containing that commit:

```sh
git show 'a855d40:docs/Docket - Product Specification and Implementation Plan.md'
```

## Scope decisions

- The release starts with capture through completion of a manual task. Git,
  Jira, and agent access must not be required. A completed plan step, a commit,
  and a recorded verification result are different facts.
- One Go core owns workspace operations. SQLite owns structured metadata,
  revision pointers, and audit; immutable Markdown owns document bodies.
  Search is derived. Start with literal search before adding a persistent index.
- Native GTK4 replaces the Wails/frontend proposal for desktop qualification.
  Prior rendering, typing, and search results do not establish save/restart
  interoperability. Neither WebKitGTK nor unpacked Electron qualified on the
  installed guest; don't weaken its sandbox policy.
- Codex CLI is the first MCP client. Launch on stdio with explicit project
  scope, read-only by default. Contributions are opt-in, bounded, and audited.
  MCP has no approval, arbitrary filesystem, shell, or publication tools.
- Keep Jira optional and read-only. Live Jira and hosting metadata are not
  offline release gates. Direct provider writes, additional adapters, native
  AI, agent launching, and cross-device collaboration are follow-ups.
- Reports are local drafts, never published automatically. Target Apache-2.0
  and checksummed Linux amd64 GitHub prerelease archives after notice review;
  publishing requires explicit approval.

### Reconciliation with the product baseline

Sections 12, 14, and 15 of the specification govern storage, evidence, and
security across all seven stages. The milestone mapping is: M0–M1 →
foundation; M1–M2 → offline CLI and GTK4; M3 → Git; M5 → MCP; M4 and M6 →
reports and optional integrations; M7 → release hardening. Moving Jira after
the offline workflow does not remove the optional read-only adapter. Live Jira
tenant acceptance is deferred. Codex contributions are still in scope, but
the approved initial write surface is one revision-checked note contribution,
not the baseline's broader draft, decision, and plan tool list.

Findings/questions/decision approval surfaces, broader desktop workflow
parity, and agent resources/prompts from the baseline have not qualified on
this candidate; the scoped checks below do not imply full baseline parity.

## Stages

These are planned command surfaces. Record results against the exact commands
and artifacts once they exist. Separate automated tests, fixture checks,
operator walkthroughs, and clean target-machine qualification.

| Stage | Depends on | Scope | Acceptance and exit |
| --- | --- | --- | --- |
| 1. Foundation/storage | None | Versioned schema, projects/Dockets, immutable revisions, optimistic writes, audit, recovery, consistent backup and fresh restore. | `go test -race ./...` and `go vet ./...`; demonstrate competing processes and interruption before DB commit, preservation of recovery content, integrity diagnostics, and a verified fresh restore. |
| 2. Offline CLI | 1 | Create/list/show/search, notes/spec, requirements and plan, resume, evidence, local draft, completion/archive and restore. | `./scripts/acceptance/offline.sh` against built CLI with network disabled; complete and restore a real manual task, reject stale edits, distinguish evidence from progress, and leave the draft local. |
| 3. Packaged GTK4 | 1–2 | Shared workspace navigation, content search and note editing. | `./scripts/package-linux-amd64.sh`, then installed Ubuntu 24.04 KVM walkthrough using one package: search → save → restart → CLI update → reject stale desktop save without losing the draft. |
| 4. Git/verification | 1–2 | Read-only branches/worktrees, Generic and Laravel profiles, requirement-to-evidence links. | `./scripts/acceptance/git.sh`; check linked and detached worktrees, dirty state and unusual paths, and try real repositories. Do not infer verification from Git or plan state. |
| 5. Codex MCP | 1–2, stage 4 evidence contract | Scoped context and opt-in contributions on stdio. | `./scripts/acceptance/mcp.sh` plus real Codex CLI walkthrough; cross-project denials, stale writes, bounded results, idempotent retries, audit attribution, and no forbidden capabilities. |
| 6. Reports/integrations | 2, 4; 5 for agent walkthrough | Editable deterministic standup and MR/PR drafts, Markdown export and optional read-only Jira. | `./scripts/acceptance/reports.sh` and `go test ./...`; compare drafts to evidence, keep missing results explicit, and fixture-test Jira import/refresh/dedup/stale state. Live Jira deferred. |
| 7. Release hardening | Prior release gates | Clean install, offline walkthrough, operator documentation, license and dependency notices, Linux amd64 packaging. | `./scripts/check.sh`, `./scripts/package-linux-amd64.sh`, `sha256sum -c SHA256SUMS` from the artifact directory, and clean-guest CLI/GTK4/MCP walkthroughs. Separately obtain release approval. |

Each substantial stage has a bounded subthread. Integrate and review in the
parent, then commit and push verified slices to `docket/rebuild` only. A blocked
external gate is not a pass; continue independent implementation and record
what was run, what was not, and what is needed to finish.

## Qualification status

- **Stage 1 storage checks: passed on Linux amd64.** `go test -race ./...`
  and `go vet ./...` cover multiprocess stale writes, process interruption
  before commit, hash integrity, and fresh restore from a WAL snapshot. Review
  regressions also cover moved workspaces, bundle/sidecar rejection, and newer
  schemas in WAL. Power-loss and network filesystems remain untested.
- **Stage 2 offline gate: not run.** The local `unshare --user --map-root-user
  --net true` probe was denied at UID mapping. Use an approved runner that
  supports an isolated network namespace or a disposable guest disconnected
  from the network. A run with services unconfigured is useful, but is not
  evidence of a network-disabled run. The built CLI passed the synthetic
  `./scripts/acceptance/offline.sh` workflow, including restored draft
  comparison and explicit distinction between plan progress and evidence.
  Using the CLI archive built from `b3d73e8`, `offline.sh ... --real` also
  recorded the actual checksum checks for both rebuild archives and restored
  the completed task and draft. No service or account was used; the host
  network was not disabled.
- **Stage 3 guest gate: blocked (no guest access).** The current host has GTK4 build dependencies
  but is not an installed Ubuntu 24.04 KVM guest. Obtain access to a disposable
  Ubuntu 24.04 Desktop amd64 KVM guest with stock security settings, an
  interactive graphical session, and the distro GTK4 runtime. Native GTK4 does
  not depend on a working WebKit/Bubblewrap preflight. On the guest, verify the
  archive checksum and use the extracted GTK4 and CLI executables against one
  fresh workspace. Record the guest image and runtime versions, display backend,
  artifact checksum, and exact text/revision at each step. After stale rejection,
  check both that the unsaved desktop text is still visible and that the CLI's
  committed revision did not change. Only then discard and reload to check
  that the desktop can read the CLI's committed content. The reference branch's
  successful search and earlier conflict checks were on separate builds.
- **Stage 4 Git fixture: passed.** `./scripts/acceptance/git.sh` exercised
  registration, linked/detached worktrees, unusual paths, index preservation,
  and stale evidence against the last observation. Registration and
  observation also succeeded against the actual rebuild worktree with the
  Generic profile. A real Laravel repository walkthrough remains open.
- **Stage 5 real-client gate: not run.** Codex CLI 0.180.0 is installed. Use
  a synthetic workspace for the real-client check because returned context
  can reach the model provider. Keep that check separate from stdio protocol
  tests and do not request credentials in chat. The built CLI passed
  `./scripts/acceptance/mcp.sh` with synthetic stdio fixtures. Read-only remains
  the default; explicitly launch with `--contributor ACTOR` to enable scoped
  note edits with expected revision and exact-retry request IDs.
- **Stage 6 report fixture: passed.** `./scripts/acceptance/reports.sh`
  exercised local generation, edit provenance, and restore. Jira HTTP
  contract tests use local TLS fixtures, and workspace fixtures cover Jira
  import, deduplication, refresh, and stale cached reads. Live Jira is deferred.
- **Stage 7 packaging mechanics: tested.** `./scripts/check.sh` and the
  qualification packager ran on the build host, and both archives from
  `b3d73e8` passed `sha256sum -c SHA256SUMS`. The extracted CLI passed the
  offline, Git, MCP, and report fixture scripts. That does not qualify either
  artifact on the installed guest. Release mode requires the license and reviewed third-party
  notices; release approval is separate.
