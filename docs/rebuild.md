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

## Historical handoff evidence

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

## Acceptance candidate: `d7e27df8dbf2afc28eab9ad77eb28ccd2cb7d886`

Starting HEAD matched the `1ec0f3e` handoff. The following checks use the
candidate, not the historical build. Build host: elementary OS 8.1
(Ubuntu 24.04 base), Linux x86_64, Go 1.27.4, GTK4 4.14.5.
`$CLI` below means the executable extracted from the candidate archive.

| Gate | Status | Candidate evidence |
| --- | --- | --- |
| 1. Storage and quality | **Passed (automated)** | `./scripts/check.sh` ran GTK-tagged race tests and vet plus cgo-disabled CLI tests. Cross-process, recovery, and restore tests passed; power-loss checks were not run. |
| 2. Manual offline CLI | **Passed (process network isolation)** | `python3 scripts/acceptance/no-network.py ./scripts/acceptance/offline.sh "$CLI" --real 'Verify the candidate archives' 'Both candidate archives match SHA256SUMS' 'Run sha256sum -c SHA256SUMS' note.md spec.md`. The inherited seccomp filter denied IPv4, IPv6, and Unix socket probes. Both checksums also matched under the same filter. The task had no evidence after the plan step was completed; the operator then recorded the actual checksum result, inspected the local draft, completed and archived the task, and verified a fresh restore. No host security setting changed. The independent `unshare --net true` probe was denied and was not used for acceptance. |
| 3. Packaged GTK4 | **Blocked (guest access)** | Both archives were built from this commit and passed checksums. No installed Ubuntu 24.04 Desktop amd64 KVM guest with an interactive graphical session was available. Content search, save, restart, competing CLI save, stale rejection, draft retention, and CLI revision preservation were **not run**. Use `docs/gtk-editor.md` on the guest. |
| 4. Git fixture | **Passed (fixture)** | `./scripts/acceptance/git.sh "$CLI"` exercised linked and detached worktrees, unusual filenames, index preservation, profile hints, and stale evidence. |
| 4. Real Laravel application | **Passed (focused task)** | Upstream `laravel/laravel` v12.0.0 (`fd51890716808d984eb467cc668b5b3a247161da`), PHP 8.4.1, Laravel 12.78.0. `php artisan test --no-ansi --filter=DocketStatusEndpointTest` failed as expected before registering the route (HTTP 404), then passed on clean disposable commit `8cf5e15cd5d22411071fecfa194dbb3bd5061a05` (1 test, 2 assertions). The extracted CLI classified the route and test changes without touching the index, showed no evidence after `plan done`, and recorded an explicit claim linked to the requirement and tested commit. The draft called it unverified. The full Laravel suite was **not run**. |
| 5. MCP stdio | **Passed (fixture)** | `./scripts/acceptance/mcp.sh "$CLI"` checked both tool allowlists, project isolation, foreign/missing equality, stale rejection after CLI save, exact replay after head changed, mismatched retry rejection, body bounds, and one attributed audit record. No approval, arbitrary file, shell, or publishing tool was listed. |
| 5. Codex CLI | **Passed (real client, synthetic data)** | Codex CLI 0.180.0: `codex -a never exec --json --ignore-user-config --ignore-rules --no-read-memories --no-subagents --ephemeral --skip-git-repo-check --web-search disabled --sandbox read-only -C "$SYNTHETIC_DIR" -c "$DOCKET_MCP_CONFIG" ...`. The config ran the extracted CLI with `mcp serve --project ID --contributor codex-qualification` and allowed only `save_docket_note`. The completed MCP event returned revision 1; independent CLI readback matched the exact requested text. |
| 6. Reports and Jira | **Passed (fixtures); live Jira deferred** | `./scripts/acceptance/reports.sh "$CLI"` checked deterministic drafts, unknown/not-run labeling, edit provenance, and restore. The real CLI workflows separately confirmed a claimed pass was labeled unverified. `./scripts/check.sh` covered the Jira GET transport with local TLS fixtures and workspace import/dedup/refresh/stale tests. No publication or live Jira call was attempted. |
| 7. Notices and packaging | **Passed (candidate build scope)** | Apache-2.0 `LICENSE`; `./scripts/third-party-notices.sh` inventoried 16 linked Go modules, included their license/patent/third-party texts and Go toolchain copyright, and reproduced the committed notice byte-for-byte. Native shared libraries are OS-supplied, not bundled. `./scripts/package-linux-amd64.sh` and `sha256sum -c SHA256SUMS` passed for both archives. Installed-guest acceptance and publication remain separate. |

`./scripts/package-linux-amd64.sh --release-candidate "$OUT"` also passed,
and `sha256sum -c SHA256SUMS` passed in `$OUT`. Both release-mode archives
contained `LICENSE` and `THIRD_PARTY_NOTICES`. The operator walkthroughs and
Codex checks used the qualification-mode CLI from the same source commit.

Qualification archive checksums (the pair to use for the guest walkthrough):

```text
c8e408a3297d433bc5e277c5de0398fa7a24dfecafa54ca4b3403b997b2d226d  docket-linux-amd64-cli-qualification.tar.gz
70daa6b5d4971742e8a86ff8e1d48618e8a021be74aea19ae94e78bcf3d8813f  docket-linux-amd64-gtk4-qualification.tar.gz
```

No archive was published. Final release approval is not implied by this ledger.

### HEAD validation: `a592c83a308cd597c142767e5af1b8821edaa6da`

`git rev-parse HEAD` identified `a592c83`, not the earlier `1ec0f3e`
handoff. `git diff --name-only d7e27df HEAD` listed only this ledger;
the application source, test scripts, and notice inputs are unchanged.
The runtime walkthroughs above remain evidence for `d7e27df` and were not
rerun or relabeled as runs on `a592c83`.

On elementary OS 8.1 (Ubuntu 24.04 base), Linux amd64, Go 1.27.4 and
GTK4 4.14.5:

- **Passed:** `./scripts/check.sh` (GTK-tagged race tests and vet, and
  cgo-disabled CLI tests).
- **Passed:** `./scripts/third-party-notices.sh > "$TMPDIR/notices"` and
  `cmp THIRD_PARTY_NOTICES "$TMPDIR/notices"`. The reviewed notice inventory
  did not change.
- **Passed:** `./scripts/package-linux-amd64.sh "$TMPDIR/archives"` and
  `(cd "$TMPDIR/archives" && sha256sum -c SHA256SUMS)`. Both archives were
  built from the exact same HEAD. The new source commit changes package
  provenance; use this pair's own checksums:

  ```text
  661d6030d12a0a522e4803eb50bca4bd25e0db68c8711393d13073f8da8dc535  docket-linux-amd64-cli-qualification.tar.gz
  24fccb3c122b71cbe933a9b98e1407554371003370aba827a15cce2426699cfe  docket-linux-amd64-gtk4-qualification.tar.gz
  ```

- **Blocked:** No installed Ubuntu 24.04 Desktop amd64 KVM guest with a
  stock graphical session was available. Guest runtime checks were not run.
  The operator needs a logged-in graphical session and a way to transfer
  both archives and `SHA256SUMS`, or a guest operator who can perform and
  record the [packaged walkthrough](gtk-editor.md).
- **Deferred:** Live Jira. The existing fixture evidence is unchanged.

### Packaged GTK4 guest acceptance: `a592c83` — passed

Reused the installed QEMU guest, `Docket clean Ubuntu install`, with a writable
overlay over the existing disk and a read-only transfer drive. QEMU 8.2.2
reported `kvm support: enabled`; the guest reported `kvm`, Ubuntu 24.04.4 LTS,
`x86_64`, Wayland, and `libgtk-4-1:amd64 4.14.5+ds-0ubuntu0.7`.
AppArmor reported `Y` and `kernel.apparmor_restrict_unprivileged_userns = 1`.
No security settings were changed; the VM ran without a network adapter.

In the logged-in desktop session, `sha256sum -c SHA256SUMS` returned `OK`
for both qualification archives listed above. Both extracted `BUILD-INFO.txt`
files reported `a592c83a308cd597c142767e5af1b8821edaa6da`.
The [packaged walkthrough](gtk-editor.md) used a fresh synthetic workspace:

1. The packaged CLI saved `Seed [guest].*` at revision 1. GTK4 search for
   `[guest].*` returned one note-content hit for `Guest Docket`; opening it
   showed the seeded note.
2. In GTK4, appended `Desktop saved` and saved. The packaged CLI read back
   revision 2 with body `Seed [guest].*\nDesktop saved\n`. Closed and
   relaunched GTK4 against the same workspace and reopened that note.
3. With `Unsaved desktop draft` visible in the revision-2 editor, saved
   `CLI revision three\n` using the packaged CLI with `--expected 2`.
   Attempting the GTK4 save reported `stale document revision: expected 2,
   current 3` and kept all three desktop draft lines in the editor.
4. A separate CLI read still returned revision 3 with exactly
   `CLI revision three\n`; revision 2 was unchanged. After explicit
   **Discard / Reload** confirmation, GTK4 displayed revision 3.

This closes the packaged GTK4 interoperability gate for the tested archive
pair. It does not qualify live Jira or authorize release publication.
