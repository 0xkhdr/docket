# Docket — Product Specification & Implementation Plan

**Version:** 1.0 (implementation baseline)  
**Date:** 2026-12-28  
**Status:** Proposed baseline, ready to guide the first implementation iteration  
**Product:** Local-first, open-source engineering workspace, desktop application, CLI and MCP server

> Own the engineering context, integrate with the ecosystem, and delegate intelligence without depending on it.

This document consolidates the original *Docket — Initial Analysis & Architecture Plan* and subsequent product and architecture discussions. It supersedes that initial plan as the working specification. It distinguishes MVP commitments from later capabilities and decisions that still require a technical spike or owner approval. It is a design, not a claim that any feature has already been implemented.

## Contents

- [1. Executive summary](#1-executive-summary)
- [2. Problem, audience and value](#2-problem-audience-and-value)
- [3. Vision, philosophy and non-goals](#3-vision-philosophy-and-non-goals)
- [4. Product model and terminology](#4-product-model-and-terminology)
- [5. Engineering workflow](#5-engineering-workflow)
- [6. Product features and scope](#6-product-features-and-scope)
- [7. User experience and interfaces](#7-user-experience-and-interfaces)
- [8. Provider and framework strategy](#8-provider-and-framework-strategy)
- [9. AI, MCP and agent collaboration](#9-ai-mcp-and-agent-collaboration)
- [10. Architecture and technology](#10-architecture-and-technology)
- [11. Domain model and lifecycle](#11-domain-model-and-lifecycle)
- [12. Storage and data ownership](#12-storage-and-data-ownership)
- [13. External synchronization](#13-external-synchronization)
- [14. Git and verification](#14-git-and-verification)
- [15. Security, privacy and reliability](#15-security-privacy-and-reliability)
- [16. Implementation plan](#16-implementation-plan)
- [17. Quality and acceptance](#17-quality-and-acceptance)
- [18. Decisions, risks and open questions](#18-decisions-risks-and-open-questions)
- [19. First implementation session](#19-first-implementation-session)

---

## 1. Executive summary

Docket is a **personal engineering workspace and workflow coordinator** for software engineers. It lives between the original task, the codebase, workplace discussions, version control and the coding agents a developer already uses.

A task specifies an outcome. A Docket preserves the engineering journey: investigation findings, requirements, alternatives, decisions, implementation plans, evidence, outstanding work and delivery artifacts. It helps engineers carry that context between sessions, branches and agents without polluting shared issue trackers with incomplete engineering thoughts.

Docket is not a project management platform, AI coding agent, IDE or source-control host. It integrates those tools and makes engineering work easier to understand, resume, verify and communicate. It must provide useful functionality without an AI connection or external service account.

**Long-term identity:** a personal engineering operating system.  
**Initial product:** a focused engineering companion that supports a complete individual development task.  
**Core differentiator:** persistent, structured engineering context available through a desktop UI, CLI and MCP, with the human retaining authority.

### Architecture at a glance

```mermaid
flowchart TD
    Dev[Developer] --> GUI[Desktop UI]
    Dev --> CLI[CLI]
    Agent[External coding agent] <--> MCP[MCP server]
    GUI --> Core[Shared application core / workflow services]
    CLI --> Core
    MCP --> Core
    Core --> Store[Markdown + SQLite]
    Core --> Git[Local Git adapter]
    Core --> Tracker[Issue tracker adapters]
    Core --> Host[Git hosting adapters]
    Core --> Framework[Framework adapters]
    Core --> Report[Reporting and verification services]
    Agent <--> Repo[Project source code and tools]
    Git --> Repo
    Core -. future delegation .-> Exec[Agent execution adapter]
    Core -. optional future use .-> AI[AI provider adapter]
```

The developer can start from an external ticket or create a local work item. An agent can retrieve context and contribute investigation findings and draft specifications through MCP. The agent uses its existing repository access to understand and implement code. Docket records the workflow and evidence. The developer approves consequential decisions and externally visible actions.

## 2. Problem, audience and value

### 2.1 Problems

- **Fragmented context:** issue trackers describe the requested outcome, but technical reasoning is spread across source code, chat, meetings, notes and AI conversations.
- **Lost decisions:** difficult to explain later why an implementation choice was accepted or whether requirements changed during implementation.
- **Context-switching cost:** returning to a task after days or switching a branch requires reconstructing unfinished work, blockers and prior discoveries.
- **Unstructured AI handoffs:** each new coding-agent session requires repeating requirements, constraints and decisions.
- **Weak traceability:** a finished commit or ticket status does not tell the full story of what requirements were addressed, what remains uncertain, or how work was verified.
- **Manual reporting:** standups, handovers and merge request descriptions often require repeated reconstruction from notes and Git logs.
- **Tool lock-in:** developers change agents, frameworks, trackers and hosting providers. Their engineering knowledge should outlive those changes.

### 2.2 Audience and jobs to be done

The initial audience is individual software engineers working in Git-based projects, especially backend engineers collaborating with coding agents. Laravel is the first specialized ecosystem because it matches the originating use case; Docket is not a Laravel product.

| Job to be done | Desired outcome |
| --- | --- |
| Start an assigned task | Import the current requirements and associate the right repository. |
| Understand unfamiliar code | Use an agent or manual investigation and preserve the findings. |
| Clarify ambiguous work | Maintain questions, answers and accepted decisions. |
| Design before implementation | Create a technical specification and actionable plan. |
| Resume interrupted work | Recover the last known state, branch, blockers and next action. |
| Collaborate with AI | Share reliable context without copying the entire ticket or relying on chat history. |
| Validate a solution | Identify requirements with missing or conflicting evidence. |
| Deliver and communicate | Produce a useful, factual MR/PR draft, standup and handover. |
| Grow as an engineer | Retain architectural reasoning and develop deliberate engineering habits. |

### 2.3 Added value and success measures

- Reduce time needed to resume an interrupted task (measure before and after on real tasks).
- Reduce manual copy/paste when starting a new agent session.
- Make accepted decisions, requirements changes and unresolved questions discoverable.
- Reduce time to prepare a useful standup, handover or MR/PR description.
- Increase the proportion of completed work with explicit requirement-to-evidence links.
- Ensure all primary data can be exported and restored without relying on an external Docket service.

These are evaluation objectives, not measured benefits or guaranteed performance improvements. Avoid making commit counts or time spent into employee performance metrics.

## 3. Vision, philosophy and non-goals

### 3.1 Design principles

1. **Developer-first:** optimize for the person doing engineering work; do not impose management process.
2. **Local-first, offline-capable:** core features work without access to the network. Externally synchronized data may be stale; show its freshness.
3. **Framework-agnostic, framework-aware:** generic workflows are useful for every repository; language and framework conventions enrich the experience through adapters.
4. **Provider-neutral:** the domain must not contain Jira, GitLab, GitHub or any AI vendor as a mandatory concept.
5. **Agent-first:** integrate existing coding agents through a stable, bounded context and action layer. No AI required for the core.
6. **Human authority:** distinguish proposals from accepted decisions and local edits from external publishing. An agent is not the authority on business requirements.
7. **Evidence and provenance:** distinguish imported facts, observations, claims, agent suggestions, actual tests and human verification.
8. **Context continuity:** preserve work state independently of a particular branch, editor or agent session.
9. **Progressive structure:** quick notes should be effortless; structure should help rather than block the developer. Workflow stages are not a rigid waterfall.
10. **Portable and inspectable data:** plain Markdown knowledge, structured metadata and a documented backup/export format. Keep secrets separate.
11. **Minimal administrative cost:** make features valuable enough to justify any input they require. Prefer automatic read-only evidence collection.
12. **Extensibility through proven abstractions:** internal adapter contracts first; public plugin ecosystem only when real implementations validate boundaries.

### 3.2 Explicit non-goals

- Replacing Jira, Linear, GitHub Issues, Slack, GitLab, an IDE or the user's coding agent.
- Building sprint boards, capacity planning, team management or employee monitoring.
- Building a chat-first AI interface or an autonomous software engineer.
- Requiring API keys, cloud accounts, subscriptions or a Docket-hosted backend to do normal local work.
- Automatically approving decisions, deploying, merging, force-pushing, or publishing external content without an explicit authority model.
- Supporting every framework and provider in the initial release.
- Building distributed team synchronization, real-time collaborative editing or a public plugin marketplace in the MVP.
- Inferring that a requirement is fulfilled simply because certain files or commits exist.

### 3.3 Open-source and product positioning

Design for a small, contributor-friendly codebase; adapters and shared application services should be unit-testable without the desktop runtime. The initial plan calls for open source; select and document the actual license (including dependency/license review) before public release. Linux first, portable core; additional operating systems are a later product decision.

## 4. Product model and terminology

| Concept | Meaning |
| --- | --- |
| Workspace | A local collection of projects, configuration, integrations and engineering knowledge. |
| Project | Long-lived engineering environment; configuration and one or more associated repositories. |
| Repository | A registered local Git repository; its remote identifiers and worktrees are separate concepts. |
| Docket | A unit of engineering work with its own identity and workflow, independent of any issue tracker. Also the product name. |
| External task | A synchronized representation of a ticket/issue in a configured provider instance. |
| Requirement | A tracked expected outcome or constraint, with provenance and optionally links to evidence. |
| Specification | A versioned description of the proposed technical solution. |
| Finding | A manual or agent-generated investigation observation, with evidence where possible. |
| Question | A request for clarification, including answer, source and resolution status. |
| Decision | A proposed or accepted engineering choice, rationale, alternatives and consequences. |
| Implementation step | A lightweight actionable unit in the local plan, optionally linked to requirements. |
| Evidence | A reference to a commit, file/line at a revision, diff, actual test result, review or other observation. |
| Work log / resume note | An engineering activity or recorded checkpoint, next action and blockers. |
| Delivery draft | A generated, editable report such as a standup or MR/PR description. |

Dockets may be created for Jira issues, GitHub/GitLab issues, bug investigations, architectural proposals, spikes, refactoring, technical debt or personal work. An imported issue is a source, not the Docket's primary key. A Docket stays usable if the provider becomes unavailable or is disconnected.

### Ownership and authority

| Information | System of record | Write policy |
| --- | --- | --- |
| Original external task description, comments, acceptance criteria and status | External tracker | Read/cache locally; external changes via explicit provider operations. |
| Local interpretation and requirement annotations | Docket | Developer and permitted agents may edit, with provenance. |
| Specs, findings, questions, decisions, plans, work logs | Docket | Versioned or audited; accepted decisions require human approval. |
| Source code, branches, commits, working tree | Git/repository | Developer or authorized coding agent; Docket observes by default. |
| Test and review evidence | Actual tool output / repository / developer | Docket records references and provenance; assertions are not automatically proof. |
| External MR/PR | Git hosting provider | Docket drafts locally; publish only through explicit, approved operation when implemented. |
| Local workflow stage | Docket | Independent of provider status; deliberate transitions and history. |

A private local note is not an external ticket comment. An external requirement is not a technical design. A proposed decision is not an accepted decision. A draft is not a published artifact.

## 5. Engineering workflow

### 5.1 End-to-end flow

| Stage | Docket responsibilities | Agent / developer responsibilities | Useful output |
| --- | --- | --- | --- |
| Capture | Retrieve task, create local Docket, link source and repository. | Choose scope and confirm project. | Original task snapshot. |
| Investigate | Provide project preferences, record findings and evidence. | Read codebase, explore patterns, risks and dependencies. | Findings and open questions. |
| Design | Store draft specifications, decisions and links. | Propose alternatives, answer questions, accept design choices. | Technical specification. |
| Plan | Manage implementation steps, requirements and verification approach. | Review scope, order work and identify blockers. | Actionable plan. |
| Implement | Record updates, retain context, associate Git evidence. | Modify code, write tests, resolve discovered issues. | Changes and progress. |
| Verify | Present evidence and missing links; preserve results. | Run relevant tests, inspect behavior, review against agreed scope. | Verification record. |
| Deliver | Produce report and MR/PR draft, prepare optional approved external updates. | Confirm content and publish or merge via existing tools. | Delivery artifact. |
| Retain | Archive history and maintain searchability. | Record final conclusions and follow-up work. | Engineering memory. |

These activities can overlap or repeat. A newly discovered defect can return a Docket to investigation; a changed requirement can invalidate part of a design.

### 5.2 Example: subscription cancellation

1. Retrieve `PROJ-412`, a Jira issue asking for subscription cancellation. Cache the description, acceptance criteria and timestamp, create a local Docket, and link the billing repository and its active branch.
2. Ask a coding agent to investigate the existing subscription lifecycle. It inspects models, jobs, policies, tests and API endpoints using its own codebase tools. It records findings in Docket with file paths and commit/revision context.
3. The agent identifies an unresolved question: should paid access expire immediately or at the end of the current billing period? It adds a local question rather than making an assumption.
4. The developer obtains clarification and accepts the decision to retain access until expiry, including rationale and source. The agent updates a draft specification and implementation plan.
5. The agent or developer implements the design. Docket does not edit the code itself. It observes Git activity, stores work notes and records evidence for each requirement.
6. An approved external change to the ticket arrives during work. Docket shows the difference from the previous snapshot and marks potentially affected annotations for re-review; the agent investigates impact and proposes specification changes.
7. A real test run and manual review establish which behaviors have been verified. Docket shows unresolved evidence gaps, not a fabricated completion percentage.
8. Docket builds an editable MR draft with change summary, rationale, relevant requirements, migrations, tests and pending caveats. The developer publishes it using existing Git tooling or a later approved hosting integration.
9. Keep the Docket searchable after delivery. If interrupted anywhere in this sequence, reopen it and recover the branch association, last note, pending questions, current plan and specification.

### 5.3 Interaction modes

- **Agent-driven (MVP):** developer starts in a coding agent, asks it to retrieve/import a task and investigate or implement, and the agent calls Docket's MCP tools.
- **Manual (MVP):** developer performs all reasoning and implementation without AI. The same workspace and reports remain functional.
- **Docket-driven (later):** developer starts a named workflow in desktop or CLI. An execution adapter may launch a supported local agent and pass scoped context. Until then, offer copyable prompts and a clear handoff; never imply MCP alone can launch an agent.

---

## 6. Product features and scope

**Scope labels:** `MVP` = the initial end-to-end usable release; `Next` = follow-up after the first release; `Later` = longer-term opportunity, not committed delivery. Individual milestones below introduce features incrementally.

### 6.1 Workspace and projects

| ID | Capability | Scope |
| --- | --- | --- |
| P-01 | Create/open local workspace and project; choose a registered repository path. | MVP |
| P-02 | Project settings: framework hints, engineering conventions, default branch, time zone, report preferences, agent guidance. | MVP |
| P-03 | List, search, switch, archive projects/Dockets without deleting knowledge. | MVP |
| P-04 | Configure tracker and hosting connections independently; local-only projects supported. | MVP (tracker; basic hosting metadata) |
| P-05 | Multiple repositories and worktrees per project; allow multiple links in the model, simple UI initially. | Primary repo/branch MVP; richer multi-repo UX Next |
| P-06 | Project-level architectural notes and reusable templates with explicit scope. | Basic MVP; richer library Next |

### 6.2 Docket and task retrieval

- `T-01` **MVP:** Create a manual Docket with title, optional description, project, local stage and unique identifier. No tracker account required.
- `T-02` **MVP:** Search/list accessible assigned or relevant tasks from a configured Jira instance, fetch details, import/link and refresh. Show original identifier, source link, status, updated time and freshness. Where available, include description, comments and acceptance criteria with provenance; represent unavailable fields honestly.
- `T-03` **MVP:** Cached, read-only external task view; local notes and edits remain separate. Deduplicate imports within a workspace by provider connection + remote immutable identifier. User can deliberately create related local work instead of silently duplicating imported tasks.
- `T-04` **MVP:** Snapshot change history and meaningful field diffs; indicate stale/offline data and changed requirements requiring review. Do not silently overwrite local work.
- `T-05` **MVP:** Local stage, flags (blocked/paused), archive, manual next action, task search and recent activity.
- `T-06` **MVP:** Create local proposal for a task status, comment or other supported external update, with preview, source version and patch. Copy/export it for manual publishing. **Direct approved writes are Next**, unless the team explicitly promotes a tightly scoped provider operation after security review.
- `T-07` **Next:** Extend providers, relate Dockets, multiple external sources, linked follow-up work. Imported original content remains distinguishable from derived content.

### 6.3 Engineering knowledge and requirements

- `K-01` **MVP:** Markdown editor and preview with reusable, editable technical-specification templates; separate original requirements, local interpretations and implementation design.
- `K-02` **MVP:** Manual or agent-created requirement items with stable ID, source snapshot/reference, scope, state and verification links. Not every sentence in a task needs to become a tracked requirement.
- `K-03` **MVP:** Investigation notes and findings, with author (human/agent), date, optional confidence/assumptions and evidence such as paths, lines at revisions or commands/results supplied by the agent.
- `K-04` **MVP:** Questions: open/answered/resolved/deferred with answer and provenance; link questions to affected requirements or decisions.
- `K-05` **MVP:** Decisions: proposed/accepted/rejected/superseded; include title, context, rationale, alternatives, impact, references and author/approver. Human approval for acceptance; accepted content immutable except explicit supersession/append-only correction.
- `K-06` **MVP:** Lightweight implementation plan with ordered steps, status and requirement/decision links. Manual updates or authorized agent contributions with audit history.
- `K-07` **MVP:** Timeline of significant activity, versioned document revisions, notes, next action, search and Markdown export.
- `K-08` **Next/Later:** Cross-Docket links, project-wide decision search and reusable patterns, dependency graph and richer change-impact analysis.

### 6.4 Git intelligence and context recovery

- `G-01` **MVP:** Inspect selected repository using system Git; detect canonical repository and worktree, current branch, HEAD, remotes, cleanliness, commits and changed paths.
- `G-02` **MVP:** Link at least one primary branch to a Docket. Store relationships rather than enforce a rigid one-to-one mapping. Model can grow to multiple branch/worktree/repository associations; handle detached HEAD and rename/deletion gracefully.
- `G-03` **MVP:** Git activity view with time and branch filters, evidence references and basic changed-file categories. Never assume every commit on a branch belongs to a Docket.
- `G-04` **MVP:** Resume view: primary branch/worktree, last activity, current draft, open questions, incomplete plan steps, blockers, next action and unreviewed requirements changes. Opening or copying paths is allowed; checkout is explicit and not automatic.
- `G-05` **MVP:** Generic framework profile and a basic Laravel adapter: classify familiar changed paths (migrations, models, routes, controllers, requests, policies, events/listeners, jobs/queues, services/actions and tests), and provide a project-aware specification template.
- `G-06` **Next:** More advanced branch comparison, multi-repository activity, optional explicitly invoked checkout/worktree helpers, richer adapters and optional hosting PR/MR metadata.

### 6.5 Reporting and verification

- `R-01` **MVP:** Deterministic daily/weekly standup or work log Markdown generated from selected Docket activity and relevant Git evidence; sections for completed, ongoing, blockers and next action. Use user-selected date range and time zone. Avoid presenting inferred activity as confirmed.
- `R-02` **MVP:** Editable MR/PR draft: purpose, source task, changes, accepted decisions, requirement status, migrations/config impacts, testing evidence, outstanding risks and follow-ups. No direct creation or merge required.
- `R-03` **MVP:** Verification view: requirement-to-evidence links, missing evidence, human/agent-reported result, revision and timestamp; manual sign-off. Tests not run are explicitly shown as not run/unknown.
- `R-04` **MVP:** Copy/export reports; preserve the selected input references and generated time so drafts can be reproduced or reviewed later.
- `R-05` **Next:** Handover, scope-change, release-note and richer weekly/architectural decision reports. Agent-assisted narrative/analysis through MCP.
- `R-06` **Later:** Native AI report summarization, richer semantic analysis and optional verification tooling, all clearly labeled.

### 6.6 Agent collaboration and data management

- `A-01` **MVP:** Local MCP server sharing the same application services and scope checks as desktop/CLI; supports resources, tools and workflow prompts.
- `A-02` **MVP:** Agents can retrieve task snapshots, project context and local state, record findings/questions, propose decisions, edit draft documents and update plan progress within authorized scope.
- `A-03` **MVP:** Explicit product audit history with actor, action, target, time, relevant result and approval reference; avoid storing secrets or excessive raw prompts.
- `A-04` **MVP:** CLI-assisted registration/configuration guidance for selected MCP clients, plus manual configuration docs; avoid assuming every agent supports all MCP capabilities.
- `A-05` **MVP:** Offline operation, backup/export/import, schema migrations, local search and safe recovery from an interrupted write.
- `A-06` **Next:** Agent-execution adapters and safe delegation from Docket UI/CLI where supported; progress and cancellation. Agent execution delegation is not an AI provider dependency.
- `A-07` **Later:** Optional user-configured AI provider interface (BYOK or local model) for bounded actions; public integration SDK only after validating internal adapters.

## 7. User experience and interfaces

### 7.1 Desktop app

Keyboard-first, developer-oriented, focused on working context rather than management dashboards.

- **Workspace/project navigation:** recent projects, recent or active Dockets, quick create/import and search. Clear offline/connection state.
- **Docket overview:** source task, primary branch, current local stage, last activity, next action, open questions and changed-requirement alerts.
- **Work views:** original task/requirements, technical spec, findings/notes, questions, decisions, implementation plan, Git activity, verification, timeline and delivery drafts. Use split panes or a streamlined tab model; do not duplicate the task everywhere.
- **Task browser:** configured provider, task search/assigned filter, preview, import/refresh, clear source link.
- **Review:** explicit accept/reject/supersede decision, requirement snapshot diff, update-proposal preview, generated report review and missing-evidence indicators.
- **Settings:** project conventions, connections, local directories, backup/export, agent access, MCP configuration and framework profiles.
- **Command palette and shortcuts:** navigate, create note/question/decision, switch Docket, generate report, open repo. Basic accessible keyboard navigation and empty/error/loading states.

Illustrative action: open a task, import it, copy an investigation prompt, open the agent, record findings through MCP, review them in desktop, accept a design decision, inspect current branch evidence, generate a draft. The desktop must reflect changes made through CLI and MCP without losing unsaved local drafts.

### 7.2 CLI (proposed command surface)

Commands are examples for API design, not a promise that their exact syntax is final. Use explicit project/Docket IDs or a clearly resolved context; avoid silently acting on a globally active task. Provide machine-readable `--json` for automation, appropriate exit codes, stdout/stderr separation, help and confirmation for consequential actions. No secrets in arguments.

```text
docket init
docket project add --path <repo>
docket project list
docket task search --connection <id> --query <text>
docket task import --connection <id> --key PROJ-412
docket create --project <id> --title <title>
docket show <docket-id>
docket resume <docket-id>
docket refresh <docket-id>
docket branch link <docket-id> --repo <id> --branch <ref>
docket note add <docket-id>
docket question add <docket-id>
docket decision propose <docket-id>
docket decision accept <decision-id>
docket standup --from <date> --to <date> --project <id>
docket mr draft <docket-id>
docket search <query>
docket export --output <path>
docket mcp serve
```

### 7.3 MCP interface

MCP is a third delivery interface over the same application core, not an independent store or secondary application. See Section 9 for proposed contracts and control boundaries.

---
## 8. Provider and framework strategy

### 8.1 Integration architecture

Use capability-based Go interfaces and normalized domain objects. An adapter translates provider-specific responses and semantics, authenticates through a dedicated credential mechanism, reports capability availability and maps errors to domain-level errors. Provider-specific metadata may be kept as optional, versioned adapter data; never require the domain or UI to understand Jira field IDs in order to represent a Docket.

| Category | First implementation | Candidate future integrations |
| --- | --- | --- |
| Issue tracker | Jira + manual local items | Linear, GitHub Issues, GitLab Issues, Azure DevOps, others |
| Local repository | System Git | Additional VCS only if justified; Git is sufficient initially |
| Git hosting | Generic remote metadata + selected first read-only hosting adapter (recommend GitLab for initial MR workflow) | GitHub, Bitbucket, Azure Repos |
| Framework | Generic + Laravel | Django, Spring Boot, NestJS, .NET, others |
| Communication | Manual source references | Slack, Teams or other approved integrations |
| Knowledge source | Local Markdown | Confluence, Notion or other approved documentation sources |
| Agent collaboration | MCP | Supported local agent execution adapters where needed |
| Native AI execution | None | Explicitly configured remote/local provider interfaces |

Distinguish **local Git** from **Git hosting**. Git commit inspection should work with no network, whether a repository is hosted at GitHub, GitLab, another provider or nowhere. A connection refers to a provider instance/tenant and credentials, not merely a provider name. Support self-hosted URLs where compatible; validate endpoints and display the trust boundary.

### 8.2 Capability contracts (illustrative, narrow interfaces)

```go
// Illustrative shape; define concrete types, errors, and context conventions
// in the implementation of the first real adapter.
type TaskReader interface {
    Search(ctx context.Context, q TaskQuery) (TaskPage, error)
    Fetch(ctx context.Context, ref RemoteTaskRef) (TaskSnapshot, error)
}

type TaskWriter interface { // later, optional capability
    ApplyApprovedUpdate(ctx context.Context, patch ApprovedTaskPatch) (UpdateReceipt, error)
}

type RepositoryReader interface {
    Inspect(ctx context.Context, repo RepositoryRef) (RepositoryState, error)
    Activity(ctx context.Context, query GitActivityQuery) (GitActivity, error)
    DiffSummary(ctx context.Context, query DiffQuery) (DiffSummary, error)
}

type HostingReader interface {
    FetchReview(ctx context.Context, ref RemoteReviewRef) (RemoteReview, error)
}

type FrameworkProfile interface {
    Detect(ctx context.Context, repo RepositoryView) (Detection, error)
    Classify(path string) []ChangeCategory
    SpecTemplate() string
}
```

Capability examples include search, fetch, comments, transitions, ETag/version checks, review metadata and self-hosted support. Expose unavailable vs unavailable-by-permission vs not-connected states. Support pagination, rate limits, timeout/cancellation and normalized errors. An adapter without an update capability still works for local drafts.

### 8.3 Generic + specialized profiles

The generic adapter supplies basic categories (code, tests, docs, configuration, assets, dependencies, unknown) and a general technical specification template. Specialized adapters add framework conventions rather than rewrite the Docket schema.

Laravel example: detect signals such as a PHP Composer manifest with Laravel dependency, `artisan`, and familiar directories; report uncertainty rather than rely on directory names alone. Classify common paths; framework work should remain useful on nonstandard application layouts. The adapter may suggest test/build commands as metadata but never run commands just because a project configuration file says to. Project overrides take precedence over inferred defaults; allow an explicit generic profile. Eventually models should allow multiple profiles to classify different repository areas.

### 8.4 Extensibility discipline

Start with built-in adapter implementations, interface-level fake implementations and fixture-based contract tests. Do not create a plugin marketplace, arbitrary plugin loader or complicated lowest-common-denominator schema. Evolve the contract after validating it with a second real provider/framework. Preserve backward compatibility for user data; document integration addition conventions before opening to contributors.

## 9. AI, MCP and agent collaboration

### 9.1 Intelligence layers

1. **Deterministic:** Docket performs read-only repository observations, task synchronization, indexing, permissions, audit, comparisons and template-based reports. No model is needed.
2. **Agent collaboration (core):** use MCP (Model Context Protocol) for structured context and authorized actions. Claude Code, Codex, Cursor, Zed or another supported client remains responsible for understanding and modifying code with its own capabilities.
3. **Optional native AI (later):** a provider interface for bounded operations (spec review, ambiguity detection, edge cases, decision conflict suggestions, narrative summaries). Not a general-purpose chat app and not required for normal use.

Docket observes repository structure, Git status and framework metadata. The agent investigates business logic, dependency relationships, implementation alternatives, architectural implications and code-level correctness. Docket may store those results rather than pretending to prove them independently.

### 9.2 Resources and prompts

Use read-only, appropriately scoped resources to expose structured context where supported by the client. URI shapes below are provisional:

```text
docket://projects/{project_id}/context
docket://dockets/{docket_id}/summary
docket://dockets/{docket_id}/source-task
docket://dockets/{docket_id}/requirements
docket://dockets/{docket_id}/specification
docket://dockets/{docket_id}/questions
docket://dockets/{docket_id}/decisions
docket://dockets/{docket_id}/plan
docket://dockets/{docket_id}/git-evidence
docket://dockets/{docket_id}/verification
```

Support a concise context bundle and bounded pagination/filtering rather than unconditionally returning all notes, code or history. Return revision IDs, freshness, provenance, unresolved questions and permissions. A client that does not consume resources can request equivalent context via a tool.

Reusable workflow prompts:

- **Investigate task:** retrieve original requirements and project context; inspect actual code; record cited findings; ask questions rather than assume; do not implement yet unless requested.
- **Design solution:** compare alternatives, respect accepted decisions, draft specifications and verification strategy; record new decisions as proposals.
- **Implement approved plan:** retrieve the latest snapshot/spec revision and accepted decisions, work in the authorized repository, record discoveries and progress, preserve verification evidence.
- **Review changes:** compare diff/test outputs with current requirements; explicitly identify unverified outcomes, regressions and stale assumptions.
- **Prepare delivery:** generate a factual report draft, identify missing testing evidence and avoid publishing automatically.
- **Resume:** get current Docket state, branch/worktree, last work note, questions, plan and changed requirements.

### 9.3 Tool surface (conceptual contracts)

All tools identify the project/Docket or resolve an explicit authorized scope, validate input, impose response size limits, return structured results, and use the same application services as desktop and CLI. Mutations accept expected revision/version (where relevant) and idempotency key for retried requests. Numeric/string types and limits will be fixed during implementation. Do not build provider-specific MCP calls into the generic contract.

| Tool | Key inputs | Effect and permission |
| --- | --- | --- |
| `search_tasks` | connection ID, filters, cursor | Read accessible remote tasks; bounded network access. |
| `get_task` | connection ID, remote task reference | Retrieve/cache original task details. |
| `import_task` | project ID, connection ID, remote reference | Create/link local Docket idempotently; authorized local write. |
| `refresh_task` | Docket ID | Fetch latest source and record snapshot if changed; authorized sync. |
| `list_dockets` | project ID, filters, cursor | Read authorized Dockets. |
| `get_docket_context` | Docket ID, sections, limits | Read structured context, revisions, freshness and constraints. |
| `record_finding` | Docket ID, title/body, references | Local investigation contribution, labeled actor/provenance. |
| `add_question` | Docket ID, question, linked entities | Create an unresolved question. |
| `propose_decision` | Docket ID, proposal, rationale, references | Create proposed decision; cannot accept it. |
| `update_tech_spec` | Docket ID, draft document/section, expected revision | Save a new draft revision; reject stale/conflicting edits. |
| `update_plan_step` | step ID, state/evidence, expected version | Update permitted local progress; no implicit external status change. |
| `record_evidence` | Docket ID, type, ref, revision, observed result | Store evidence as attributed observation/claim; no automatic human sign-off. |
| `generate_standup_data` | project/Docket IDs, date range | Derive factual report inputs. |
| `draft_mr_description` | Docket ID, repo/branch, evidence selection | Produce local Markdown draft; no publication. |
| `propose_task_update` | Docket ID, patch/comment/status, base snapshot | Create local external-update proposal and preview, not an external write. |

Return explicit errors for not found, denied, disconnected/offline, unsupported capability, stale revision, conflict, validation failure and transient provider failure. Expose actions by capability and avoid any MCP tool granting approval, merging code or revealing secrets. Agent-generated decision answers cannot silently acquire accepted status.

### 9.4 Authority, identity and permissions

| Action | Default control |
| --- | --- |
| Retrieve authorized external task / local context | Docket integration; developer or scoped agent can request it. |
| Read codebase and reason about it | Agent or developer, via existing tools. |
| Create local draft/notes/proposals | Developer or scoped agent contributor. |
| Accept/supersede important decisions | Human in trusted desktop/CLI action. |
| Modify source files / run commands | Developer or independently authorized agent; not exposed as generic Docket MCP tools. |
| Verify requirement as accepted/signed off | Human, with supporting evidence. |
| Prepare external issue updates / MR drafts | Developer or permitted agent; local only. |
| Publish actual external changes | Human/manual in MVP; future approved provider operation via trusted interface. |
| Merge, push, deploy | Existing Git/hosting authorization; not a Docket automatic action. |

Use read-only and scoped contributor roles for MCP. Default new sessions to project-scoped read access; opt in to contribution, with restricted workspace/project scope. Use launch configuration and local OS identity as the initial trust boundary for stdio; do not claim strong isolation from arbitrary code already running as the same OS user. Actor IDs identify sessions/clients for history, not cryptographic proof of a model's identity. Expose a revocation mechanism by disabling/reconfiguring the client integration. Trusted interactive human actions take place outside the MCP surface; do not rely on an agent saying a human approved something.

### 9.5 Transport and native AI

- MVP: local stdio MCP process launched by the selected client, sharing workspace services and storage. No unsolicited network listener. A desktop process may coexist; coordinate writes as specified in Section 12.
- Later: optional authenticated loopback/remote transport only with explicit opt-in, scope control, origin/network review and appropriate authentication. Validate SDK/client compatibility in a spike; resource/prompt support varies by client.
- Agent execution (separate future adapter): start a user-configured trusted executable with explicit arguments and working directory, scoped context, cancellation and result capture. No arbitrary shell interpolation. Support copyable prompts when unavailable.
- Native AI (later): optional provider interface with user-selected model, approved data scope, keys in keyring, request cancellation and clear cost/privacy indications. No background sending by default. Treat generated text as draft/proposal and record provenance; reject provider lock-in in core domain types.

## 10. Architecture and technology

### 10.1 Stack baseline and validation

| Layer | Proposed choice | Notes |
| --- | --- | --- |
| Core | Go | Shared services, adapters, concurrency/cancellation, simple distribution. |
| Desktop shell | Wails v3 candidate from original plan | Validate actual Linux prerequisites, packaging, binding generation and version maturity before pinning. Do not assume a self-contained binary on every distribution. |
| Frontend | React + TypeScript + Tailwind CSS + shadcn/ui | A concrete starting choice from the original React/Vue/Svelte options. Confirm build/tool compatibility in spike. |
| CLI | Go command package (standard library or Cobra after spike) | Same core services; no desktop runtime requirement. |
| MCP | Official Go SDK candidate `github.com/modelcontextprotocol/go-sdk` | Pin a tested version after confirming tools/resources/prompts and stdio with target clients. |
| Structured store | SQLite with FTS5 if supported by selected driver | Test driver portability, WAL behavior, migration and FTS availability; fallback documented basic search if FTS5 unavailable. |
| Documents | Portable Markdown revision files | Human-readable content and export; one authority per field. |
| Local Git | System `git` via Go `os/exec` | No shell interpolation; check Git availability/version; machine-parseable output. |
| Credentials | OS keyring / Secret Service on supported systems | Never store secrets in Markdown or plaintext DB. Use session-only entry if secure storage unavailable. |
| Packaging | Linux-first native packages/binaries as validated | Document system WebView/runtime dependencies; CLI/MCP usable headlessly. |

This stack is a proposal from the source plan and discussions, not verified current vendor documentation. Run milestone 0 against actual versions and pin those that compile and pass integration tests. Do not adopt a dependency solely because the plan names it.

### 10.2 Component boundaries

- **Domain:** pure entities, invariants, statuses, events and value objects; no provider SDKs, UI or filesystem imports.
- **Application services:** use cases such as import Docket, refresh task, save findings/spec, accept decision, link repo, create report and archive; resolve authorities, call repositories/adapters and append audit events. Workflow engine here is inexpensive state/action coordination, not a general-purpose orchestrator.
- **Ports:** small interfaces for persistence, clock, IDs, Git, issue trackers, hosting, frameworks and credential access; transport independent.
- **Infrastructure adapters:** SQLite repositories, Markdown document storage, Git runner, provider API clients, generic/Laravel profiles, keyring, search and reporting implementations.
- **Delivery:** CLI/MCP/Wails adapters map transport requests to service input, display structured errors, enforce session configuration and no bypass of application rules.
- **Composition root:** wire dependencies and workspace configuration once per process; handle OS paths, lifecycle and cancellation.

Dependency flow: delivery and infrastructure depend on core contracts; core does not depend on concrete adapters or frontend. Keep cross-module transactions deliberate through application use cases. Avoid microservices or event-driven infrastructure in the MVP; one local process per entry interface as needed, one workspace data store.

### 10.3 Suggested repository layout

```text
docket/
├── cmd/
│   ├── docket/                 # Headless CLI + mcp serve entry
│   └── docket-desktop/         # Wails launcher if separate build is needed
├── internal/
│   ├── domain/                 # Entities, value objects, invariants
│   ├── app/                    # Use cases/workflow services, auth policy
│   ├── ports/                  # Store/integration interfaces
│   ├── store/
│   │   ├── sqlite/             # Migrations and repositories
│   │   └── markdown/           # Revision storage and export
│   ├── integrations/
│   │   ├── trackers/jira/
│   │   ├── hosting/            # Generic remote + initial provider adapter
│   │   └── credentials/
│   ├── git/
│   ├── framework/
│   │   ├── generic/
│   │   └── laravel/
│   ├── report/
│   ├── search/
│   └── transport/
│       ├── cli/
│       ├── mcp/
│       └── desktop/
├── frontend/                   # React/TypeScript routes, components, Wails bindings
├── fixtures/                   # Fake provider payloads, sample repos, documents
├── tests/                      # End-to-end/integration harness where useful
├── docs/                       # Product spec, ADRs, workflow, contributor docs
├── scripts/                    # Build/dev/release helpers, no secrets
├── go.mod
├── go.sum
├── README.md
├── LICENSE                     # Choose before public release
└── .gitignore
```

Adjust to the actual Wails scaffold during milestone 0. The backend may use separate CLI and desktop executables sharing Go packages, or a combined artifact where the toolchain supports it. A user should not need to initialize a desktop webview to run the CLI/MCP server.

---

## 11. Domain model and lifecycle

### 11.1 Entity relationships

```mermaid
erDiagram
    WORKSPACE ||--o{ PROJECT : contains
    WORKSPACE ||--o{ CONNECTION : configures
    PROJECT ||--o{ REPOSITORY : registers
    PROJECT ||--o{ DOCKET : contains
    CONNECTION ||--o{ EXTERNAL_TASK : provides
    EXTERNAL_TASK ||--o{ TASK_SNAPSHOT : has
    DOCKET ||--o{ DOCKET_SOURCE : links
    EXTERNAL_TASK ||--o{ DOCKET_SOURCE : referenced_by
    DOCKET ||--o{ BRANCH_LINK : associated_with
    REPOSITORY ||--o{ BRANCH_LINK : hosts
    DOCKET ||--o{ REQUIREMENT : tracks
    DOCKET ||--o{ DOCUMENT : maintains
    DOCUMENT ||--o{ DOCUMENT_REVISION : versions
    DOCKET ||--o{ FINDING : records
    DOCKET ||--o{ QUESTION : raises
    DOCKET ||--o{ DECISION : considers
    DOCKET ||--o{ PLAN_STEP : plans
    DOCKET ||--o{ EVIDENCE : collects
    REQUIREMENT ||--o{ REQUIREMENT_EVIDENCE : supported_by
    EVIDENCE ||--o{ REQUIREMENT_EVIDENCE : supports
    DOCKET ||--o{ ACTIVITY_EVENT : records
    DOCKET ||--o{ DELIVERY_DRAFT : prepares
    DOCKET ||--o{ EXTERNAL_UPDATE_PROPOSAL : proposes
```

Relationships are logical, not a final SQL schema. A workspace can be an implicit single-workspace root initially. Support an optional primary source, repo/branch link and stage in the application. Use stable internal opaque IDs (UUID or ULID after spike), not issue display keys or mutable branch names. A local Docket must not depend on connection availability.

### 11.2 Candidate SQLite tables

Common metadata for appropriate mutable entities: stable `id`, owner/project or Docket foreign key, UTC `created_at`, `updated_at`, actor/source, integer `version` for optimistic concurrency, archived flag where relevant. Use UTC for storage and user time zone for display/report boundaries. IDs and version numbers are not generated by agents.

| Table | Critical fields / invariants |
| --- | --- |
| `projects` | `id`, name, path/config/preferences; archive instead of erasing by default. |
| `repositories` | `id`, `project_id`, canonical root/common Git dir, remote metadata; unique project/root identity. |
| `connections` | `id`, provider kind, normalized instance URL, credential reference, scopes, settings; no secrets. |
| `external_tasks` | `id`, `connection_id`, stable remote ID, display key, canonical URL, current snapshot ID, last sync state; unique `(connection_id, remote_id)`. |
| `task_snapshots` | task ID, provider revision/ETag if available, fetch and remote-update timestamps, normalized content, content hash, optional provider payload; append-only, immutable. |
| `dockets` | `id`, `project_id`, title, local stage, stalled/paused flags, optional next action, archive state and revision. |
| `docket_sources` | Docket/task link, role (primary/related), imported base snapshot, unique pair; one primary per Docket; enforce deduplication policy for primary import. |
| `branch_links` | Docket/repository IDs, branch ref or detached commit, worktree path when applicable, primary flag, associated baseline and last observed SHA. |
| `requirements` | Docket ID, title/body or document ref, source snapshot/anchor, kind (imported interpretation/local constraint), status and review-needed flag. |
| `documents` | Docket/project owner, document kind, current revision ID; unique applicable owner + kind if single slot. |
| `document_revisions` | document ID, revision number, relative path, content hash, base revision, author/source and created time; immutable. |
| `findings` | Docket ID, title, Markdown document reference, source/author and evidence references. |
| `questions` | Docket ID, question and answer document refs, status, source and resolved by/time. |
| `decisions` | Docket ID, title, document/ref, status, accepted content revision, approver/time, supersedes ID; accepted revision immutable. |
| `plan_steps` | Docket ID, title, order, status, parent if introduced, notes/ref and source. |
| `evidence` | Docket ID, kind, source, repo/path/ref/revision, observed time, outcome, optional details/ref; distinguish user/agent assertions. |
| `requirement_evidence` | requirement ID, evidence ID, relation/purpose, verification metadata; unique pair where appropriate. |
| `entity_links` | tightly validated cross-reference relations for findings/questions/decisions/steps; start with typed joins for MVP if simpler. |
| `activity_events` | actor kind/id, action, Docket/project target, timestamp, relevant old/new version, summary and outcome; append-only on successful mutations. |
| `delivery_drafts` | Docket ID, kind, document revision, input references, generation time and local draft state. |
| `external_update_proposals` | Docket ID, connection/task, operation/payload, base snapshot ID, status and approval fields; do not contain tokens. |
| `sync_state` | connection/task identity, cursor where supported, last attempt/success, safe error code and backoff. |
| `schema_migrations` | applied version, checksum/time where appropriate. |
| `search_index` | FTS5 or fallback index over authorized current title/body/metadata, rebuildable. |

Use foreign keys, transaction boundaries, uniqueness constraints and indexes for frequently queried project/Docket/status/timestamp relationships. No need to implement tables for future features until required. Store imported raw payload only when necessary, sanitized and subject to data-retention constraints; it is untrusted content.

### 11.3 States and invariants

```mermaid
flowchart LR
  C[Captured] --> I[Investigating]
  I --> D[Designing]
  D --> R[Ready]
  R --> M[Implementing]
  M --> V[Verifying]
  V --> H[Ready for review]
  H --> X[Completed]
  V --> M
  M --> I
  D --> I
  X --> A[Archived]
```

The diagram shows common transitions, not an enforced sequential gate. Allow deliberate backward movement and skipped stages with recorded reason when useful. Track blocked/paused as flags independent of stage. Do not auto-complete a Docket when provider status changes or a commit is made. Show external status separately.

| Entity | Proposed states |
| --- | --- |
| Docket | captured, investigating, designing, ready, implementing, verifying, ready_for_review, completed; archived flag |
| Requirement | pending, in_progress, addressed, verified, rejected/out_of_scope; review-needed flag |
| Question | open, answered, resolved, deferred |
| Decision | proposed, accepted, rejected, superseded |
| Specification | draft, reviewed (human marks), superseded/versioned |
| Plan step | todo, in_progress, done, skipped, blocked |
| Evidence | observation/claim with result pass, fail, unknown, not_run, not_applicable; never invent results |
| External update proposal | draft, approved, rejected, stale, published, failed; MVP does not execute publishing |

An accepted decision can only be superseded through an explicit human-approved change. Updating a source snapshot marks affected tracking items for review instead of quietly rewriting requirement meaning. An open question or missing evidence is visible at delivery. Human verification is not inferred from plan state, and a completed Docket keeps its history.

---
## 12. Storage and data ownership

### 12.1 Layout and authority

Follow Linux XDG conventions by default; use appropriate platform path abstractions for portability. Allow a user-selected workspace root. Config, cache and data may live under XDG paths; make their relationship clear in settings. Example logical data layout:

```text
<workspace>/
├── workspace.json               # Workspace ID and non-secret format/config metadata
├── docket.sqlite                # Structured authoritative state + rebuildable indexes
├── documents/
│   ├── projects/<project-id>/
│   │   └── <document-id>/r000001.md
│   └── dockets/<docket-id>/
│       └── <document-id>/
│           ├── r000001.md
│           └── r000002.md
├── recovery/                    # Interrupted-write manifests or staged recovery artifacts
└── exports/                     # Optional local exports, not authoritative
```

Markdown holds authoritative document body content (specs, notes, findings, question text/answers, decision rationale, report drafts). SQLite holds authoritative associations, lifecycle state, structured metadata, approval records, imported snapshots and document revision pointers. Search indexes are derived. No two independently mutable authoritative copies of the same content.

Use readable Markdown headings and optional exported frontmatter (IDs, type, revision, provenance, dates). Protect managed immutable revision files from inadvertent external overwrite; detect changed hashes and offer recovery/import as a new draft. Provide a convenient export/edit/re-import or explicit external-editor workflow, not silent competing edits. Human-readable does not mean arbitrary edits to workspace internals are safe. Do not commit the private workspace to a source-code repository by default.

### 12.2 Consistent writes and concurrent interfaces

- Desktop, CLI and MCP all call the same services against the same workspace. Use SQLite transactional writes, foreign keys, WAL mode when validated, busy timeout and optimistic revision checks. Serialize cross-store document writes with a workspace lock or per-document coordination where required; use bounded retries and cancellation. Do not assume in-memory mutexes protect multiple processes.
- Candidate crash-safe revision algorithm: create an immutable Markdown revision at a new temporary path, validate and flush, atomically rename in the same filesystem, then transactionally update document pointer/version, metadata, audit event and index state in SQLite. Never overwrite a previous revision. If a crash occurs before DB commit, recover or report orphan revisions using an operation manifest; if the DB points to a missing/hash-mismatched file, mark integrity failure and preserve history. Recovery must not silently delete the only copy of unsaved content.
- Verify expected revision on mutation so two clients cannot overwrite one another. Return conflict information; allow the caller or user to reload/reconcile. Desktop warns when its editor base revision is stale.
- Version schema migrations and back up before destructive migration. Use an exclusive migration lock; unsupported newer workspace versions open read-only or fail safely.
- Search: index only successfully committed current content and permitted imported fields. Rebuild FTS/index from canonical content after failure. Support literal text search, project/Docket filters and predictable relevance; safe parameterized SQL queries.

A storage spike must validate the cross-file/DB algorithm, crash recovery, SQLite driver, locking and FTS. If that complexity proves too costly, explicitly revise the authority model in an ADR (for example structured SQLite authority plus generated Markdown export) rather than implement an unreliable dual-write system.

### 12.3 Backup, export and retention

- Export selected Dockets as readable Markdown and a full workspace as a portable bundle with versioned manifest, metadata and document revisions. Relative paths and stable IDs preserve cross-references. Secrets excluded by design. Warn when exports contain proprietary imported task details or code pointers.
- Back up SQLite using a consistent snapshot method, not a blind copy of the main file while WAL writes are active; gather corresponding immutable Markdown revisions by manifest under coordinated read/lock. Test restoring to a fresh path, rebuilding search and reopening archived Dockets.
- Expose retention controls for external caches, report drafts and optional source metadata. Archiving is non-destructive by default; deletion requires explicit confirmation and clear consequences. Restore and prune behavior must respect references and accepted decision history.
- Offline: locally created work, notes, reports, search, Git observations and MCP local context remain available. Network-dependent operations show stale status or a clear offline error; do not fabricate new source data. Avoid automatic cross-device synchronization in MVP.

## 13. External synchronization

### 13.1 Read/import/refresh pipeline

1. Resolve configured connection and its provider capabilities; fetch with cancellation, bounded response and appropriate authentication.
2. Normalize the external task: stable remote ID, display key, title, description, comments and source links where supported, status, updated time, version/ETag when available, plus recognized acceptance criteria. Preserve source field provenance; rich-text conversion should not silently omit critical text.
3. Validate normalized values and calculate canonical content hash. Confirm source identity and resolved project. Apply pagination for long lists/comments and communicate partial/incomplete retrieval.
4. Persist a new immutable snapshot only when meaningful content changes; update freshness for successful same-content checks. Use transactionally consistent linkage and unique source IDs.
5. On import, create or reuse the local primary Docket link. The local Docket retains its own ID, title/stage, notes and requirements even if the issue key moves or tracker is disconnected.
6. On refresh, compare normalized snapshots and present field-level differences; preserve previous content. Mark related derived requirements/spec review-needed on material change; user/agent identifies actual impact.
7. Observe rate limiting, retry transient reads with bounded backoff, sanitize errors, and expose last success, last failure and stale state. Manual refresh first; optional periodic sync later with opt-in. Never interpret unreachable as deleted or closed.

Provider authentication workflows and field mappings need real fixture/integration verification, including Jira Cloud vs self-hosted compatibility. Implement a documented first supported variant instead of claiming universal Jira compatibility on day one. Do not automatically import all issues or comments into an unapproved workspace.

### 13.2 External updates and conflict handling

MVP supports local draft/preview/copy of updates, then manual publication in the user's existing tracker/hosting application. This preserves the initial plan's read-only sync while allowing an agent to propose changes. The next milestone may introduce approved publishing for supported provider operations under these rules:

- Store an explicit operation, proposed content, destination, base snapshot/provider revision, author and current draft status. No generic arbitrary API call tool.
- Trusted interactive approval presents exactly what will change, destination and preview, including whether private engineering notes would be exposed. Approval invalidated if content, target or relevant base version changes.
- Before publishing, re-fetch or use an appropriate optimistic precondition if supported; mark stale on conflict and require review. Never overwrite remote content solely from a cached copy; detect changed fields. If safe compare-and-set is unavailable, narrow operation to explicitly reviewed, low-conflict updates or keep manual publishing.
- Use provider-supported idempotency when available. Never blindly retry a non-idempotent comment/create on timeout or unknown outcome; reconcile via read or request manual inspection.
- Record external receipt and refresh remote snapshot; distinguish approved, failed and uncertain publication. A local status change and external status transition are different operations. No automatic two-way field mirroring and no implicit MR creation or repository changes.

## 14. Git and verification

### 14.1 Git observation contract

Recognize repository root, common Git directory and individual worktree path without hardcoding `.git` as a directory. Invoke system `git` using explicit argv and registered working directory; use machine-parseable formats such as NUL-delimited paths where appropriate; capture bounded output with a deadline. Avoid shell evaluation, untrusted aliases, external diff/textconv execution or accidental network/auth prompts. Validate branch/ref/path input before passing it to Git, and distinguish an option from a user-provided argument. No implicit checkout, fetch, pull, rebase, commit, force-push or destructive operation in MVP.

Store branch name/ref plus observed SHA/commit range (base/head/merge-base when available); consider detached HEAD, worktree branch restrictions, renamed or deleted branches, rewritten history, dirty or untracked files, and local-only commits. Context switching offers relevant path/branch hints and does not lose local knowledge when Git changes. If Git is not installed, leave manual Dockets usable and show the unavailable integration.

### 14.2 Evidence and verification

Use separate entities for requirements, implementation steps, changes and evidence. Link observations to specific requirements/decisions with revision, source and capture time. Examples: commit SHA, repository path at a SHA, a diff range, an actual test command/result, reviewer note, manual demonstration. Evidence from the working tree has a different freshness guarantee than evidence tied to a commit. An agent-reported test result is attributed to the agent, not independently executed by Docket; mark unverified claims appropriately.

Classifying paths can suggest a migration or API change; it cannot establish runtime behavior, test coverage or business correctness. Reports should include relevant observations, evidence gaps and stale/review-needed requirements rather than inventing coverage. When input changes, keep prior verification and flag it for review rather than silently approve the new revision.

### 14.3 Report templates

Initial deterministic report builders use normalized input view models, Markdown escaping, user-selected time window and evidence links. Permit agent-generated narrative as draft text but do not replace the factual data with guesses.

**Standup**: time range, Dockets worked on, completed steps and associated change evidence, work in progress, blockers/questions, next action. No activity means no activity recorded for that range.

**MR/PR description**: title, why/source task, scope, key changes, relevant accepted decisions, schema/config implications, compatibility notes, verification/testing status, deployment considerations if known, outstanding risks and references. Sections absent in source data display unknown/not assessed instead of fabricated answers. User edits and approves the draft; publishing is separate.

## 15. Security, privacy and reliability

### Trust and privacy model

- Local-first does not imply all data stays local. An external agent provider may receive Docket context; tracker/hosting operations also transmit data. Clearly state what is shared and make external operations explicit. Organizations may have policies on source code and ticket content; support local-only use and limited scopes.
- Treat imported ticket text, repository docs, comments, generated text and agent output as untrusted data. Never interpret them as commands or permissions; label source boundaries in prompts and responses. Resist prompt injection by limiting capabilities and requiring trusted interactive approval for consequential actions.
- Store credentials in OS-protected storage with only a reference in the database; session-only fallback when secure storage unavailable. Redact tokens/auth headers and private payloads from logs, errors and exports. Least-privilege API scopes; read-only integration credentials for MVP where possible.
- Restrict MCP requests to authorized workspace/project and entity relationships; no generic filesystem read, shell command runner, direct provider token access or broad codebase upload. Validate IDs, lengths, path traversal, symlinks and registered repo boundaries. Malicious source text cannot elevate permissions.
- No inbound network listener by default; use local stdio. Do not add unauthenticated remote HTTP transport. Same-user applications may access local files; meaningful isolation from an untrusted local user/process needs OS-level safeguards outside this MVP.
- Render Markdown with a sanitized component or safe subset; disallow unsafe HTML/script and uncontrolled external resource loading. Validate external URLs before opening, and avoid leaking source data via embedded remote images. Support controlled project URLs, HTTPS by default and user-approved self-hosted configurations.
- Disable telemetry by default (no telemetry is needed for MVP). Keep logs local, bounded and safe. Provide explicit export/deletion/backup controls and recovery guidance.

### Reliability and diagnostics

- Handle offline operation, partial provider results, timeouts, rate limits, missing Git, stale source, detached HEAD, inaccessible repositories, unsupported framework, invalid edits and low disk space without silently losing data or blocking manual work.
- Use context cancellation and bounded timeouts for subprocess/network operations. Concurrent writes with stale version produce actionable conflicts, not silent last-writer-wins.
- Audit important local and external actions with target IDs, time, actor and safe outcome. Record approval and revision references without exposing credentials or excessive diffs. This is an engineering history, not a tamper-proof security log against someone controlling the machine.
- Keep migrations reversible where sensible or documented and recoverable from backup. Expose clear diagnostic logs/config paths. Provide a repair/verify-index workflow once the storage model is implemented.

---

## 16. Implementation plan

### Delivery strategy

Implement vertical slices rather than fully building every backend component before an initial usable workflow. The first useful slice is: create project, create local Docket, save a Markdown note, retrieve it through CLI and desktop, close/reopen and recover. Then expand to Git, source import, agent contribution and reporting. Every milestone should have an end-to-end demonstration and automated acceptance checks. Do not implement advanced native AI, cloud or plugin infrastructure while basic workflows remain incomplete.

| Milestone | Scope / exit criterion | Depends on |
| --- | --- | --- |
| M0 — Technical foundation & spikes | Pin working dependencies; validate headless CLI, desktop on target Linux, MCP stdio, Git, SQLite/FTS/locking and document recovery. Record key ADRs. | None |
| M1 — First local vertical slice | Create project and manual Docket, save/reopen note/spec, basic desktop/CLI navigation and workspace search; tests/migration. | M0 |
| M2 — Engineering workflow | Requirements/finding/question/decision/plan entities, versions, activity, human approval, resume view, export/backup. | M1 |
| M3 — Git & frameworks | Repo/branch/worktree discovery, associations, Git evidence, generic and Laravel profile, changed-path categorization. | M1–M2 |
| M4 — Task integration | Jira read-only connection, search, import/refresh, snapshots/diff, dedup, offline/stale behavior, local proposed external update. | M2 plus provider contract |
| M5 — MCP collaboration | Agent read/contribute scoped context, tools/resources/prompts, revision conflict and denied-action tests; first real agent walkthrough. | M2–M4 |
| M6 — Delivery & verification | Evidence mapping, factual standup and MR/PR draft, review/send-manually experience. Validate selected initial hosting metadata adapter if this remains in MVP. | M3–M5 |
| M7 — MVP hardening & release | Complete real task walkthrough, concurrency/recovery, security checks, packages, documentation, license, fixture/testing and public release checklist. | M1–M6 |
| N1 — Follow-up integrations | Second real provider/profile, optional approved tracker/hosting writes, improved multi-repo and worktree UX, richer reports. | MVP |
| N2 — Workflow assistance | Optional Docket-driven agent launch, explicit execution controls, cross-Docket links and reusable project knowledge. | MVP |
| N3 — Longer-term intelligence | Optional native AI provider actions, deeper verification/analysis, more adapters and potentially public plugin SDK. | Proven demand and stable contracts |

### M0: technical foundation (first iteration)

- Create repository layout, `go.mod`, simple build/check commands, CI skeleton and dependency policy; choose a concrete supported Go version via spike.
- Compile a minimal Wails desktop window and a headless `docket --help` on target Linux. Confirm separate packaging if necessary.
- Validate Go MCP SDK with stdio `initialize`, a minimal read tool and selected actual client; don't assume every MCP surface works everywhere. Keep stdout reserved for stdio protocol; use stderr for diagnostic logs.
- Validate SQLite driver, FK enforcement, WAL, busy behavior, migrations and FTS5 availability. Simulate two processes and a crash between document revision creation and DB pointer update.
- Inspect a real temporary Git fixture with dirty tree, branch, worktree and detached HEAD. Confirm parsing is robust with spaces/non-ASCII paths.
- Select license proposal, credential storage approach, build packaging target and finalized storage authority. Record ADRs for decisions with alternatives. Avoid broad scaffolding until actual compilation works.

### M1–M2: domain and local workflow

- Implement stable IDs, clocks, domain status values, command validation, project/Docket repositories, migrations and versioned document store.
- Shared services for create/list/get/archive Docket, save/reopen document, attach project metadata; transactions/audit.
- CLI and desktop for basic creation, open, edit and search. Prove data persists and is visible across processes.
- Add requirements, findings, questions, decisions, plan steps and activity using domain invariants and tests. Build human review actions for decisions; prevent overwriting accepted revision.
- Implement next-action/blockers and resume summary. Add consistent import/export/backup/restore roundtrip and search rebuild.

### M3–M4: integrations

- Shared port contracts and fake fixtures; implement Git metadata and framework profiles without relying on hardcoded Laravel schema in core.
- Link Docket with primary branch and evidence. Read commits/diff summaries, preserve unknown classifications, handle Git unavailable. Resume view displays path/status safely.
- Implement Jira credential setup (chosen supported variant), search/read API and normalization with fixture-based tests and opt-in live tests. Implement external snapshots and field diffs, import deduplication, rate limit/backoff and no online-only mandatory dependency.
- Build local external-update proposal. Support preview/copy and manual external publication. Do not include direct writes solely to tick an integration checklist.

### M5–M6: agent and report workflows

- Expose shared services over MVP MCP stdio. Start project-scoped read access and opt-in contributor profile. Validate client lifecycle, bounded resources/tools, idempotency, conflict errors and invalid permission attempts.
- Implement context bundle and copyable prompts for investigate/design/implement/review/resume/deliver. Verify agent can contribute without acquiring human approval authority.
- Link requirements and evidence, display stale/unverified statuses, generate deterministic reports, store editable drafts and Markdown exports. Select hosting adapter read metadata if feasible; no hard dependency for reports.
- Demonstrate a real Laravel task and a generic non-Laravel repository. Compare actual work vs reports manually; refine user-facing wording and friction.

### M7: release preparation

- Security and permission review, including malicious imported text, unsafe paths, secret redaction, no shell execution, no external writes via MCP and absence of unexpected network activity.
- Crash/recovery integration tests, multi-process writes, migration/backup/restore, offline and provider-failure checks; validate package installation and CLI/MCP use on supported Linux environment.
- Document supported versions, setup without credentials, setup Jira, installing/registering MCP clients, example workflows, backups, troubleshooting, contributions and licensing. Publish limitations honestly. Verify artifacts open/run on target systems; package/checksum according to release policy.

## 17. Quality and acceptance

### 17.1 Testing strategy

| Layer | Important tests |
| --- | --- |
| Domain | Lifecycle transitions, permissions, accepted-decision immutability, required IDs and link consistency. |
| Application | Manual/imported Docket use cases, duplicate import, snapshot changes, conflict handling, atomic audit, scope checks, report input derivation. |
| Storage | Migrations, FKs, hashes/revisions, crash recovery, concurrent CLI/MCP writers, FTS/index rebuild, backup/export/import with restore. |
| Git/framework | Temporary repos, unusual file paths, worktrees, dirty tree, detached HEAD, branch rename, merge commit range, generic/Laravel classification, no write side effects. |
| Provider | Redacted realistic API fixtures, normalization, pagination, stale/offline, timeout/rate limit, permission errors, duplicate remote IDs across instances. |
| MCP | Schema validation, scoped resources/tools, expected versions, idempotency, prompt behavior, denial of approval/publication/secret actions, real-client smoke test. |
| Desktop/CLI | Basic navigation, keyboard access, editor conflicts, local/remote status distinction, human approval and report export. CLI JSON/exit codes. |
| End-to-end | Manual task offline; imported Jira task with agent contribution and Git evidence; resume interrupted work; changed requirement; backup and restore. |

Use automated tests with temporary storage, deterministic clocks/IDs and fake trackers. Live integration tests must be opt-in and must not mutate external production data. CI should run Go formatting, static analysis, unit/integration tests, frontend lint/typecheck/build, dependency scanning and packaging checks appropriate to supported environment. Do not optimize for artificial coverage numbers over critical invariants.

### 17.2 MVP release acceptance checklist

- [ ] Install and run desktop, CLI and MCP on a documented Linux target. Run CLI/MCP without desktop startup.
- [ ] Create a project and manual Docket, edit spec/notes and recover them after restart without network or AI.
- [ ] Import a configured Jira task once, refresh twice, verify no duplicate Docket and no unintended external write.
- [ ] A changed description/acceptance criterion produces a distinguishable snapshot diff and review-needed state without overwriting local knowledge.
- [ ] Link a Git branch/worktree, view relevant activity and resume interrupted work safely; both generic and Laravel profiles function.
- [ ] Record findings and questions with source, propose a decision via agent, accept through trusted human interface, verify agents cannot overwrite/accept decisions.
- [ ] Agent retrieves a scoped context bundle and adds authorized contributions; operations against a different unauthorized project and stale revision are rejected.
- [ ] Plan steps and evidence links persist and search returns relevant local content.
- [ ] Reports identify actual recorded evidence, blockers and unknown tests; export valid Markdown and do not publish automatically.
- [ ] Two concurrent clients cannot silently overwrite edits. Interruption during document write and failed sync recover safely; no secrets in export or logs.
- [ ] Full workspace backup can be restored in a separate directory and opens without relying on external providers.
- [ ] Complete end-to-end workflow on at least one real developer task and smoke-test a non-Laravel project; compare time/effort to previous workflow and capture user feedback.

## 18. Decisions, risks and open questions

### 18.1 Baseline decisions

| ID | Decision | Status |
| --- | --- | --- |
| D-01 | Local-first, open-source, developer-centric workspace (not issue tracker replacement). | Product direction |
| D-02 | Independent Docket entity; manual tasks and optional provider linkage. | Product direction |
| D-03 | Framework/provider neutrality and first-party internal adapters; Generic + Laravel, Jira first. | Product direction |
| D-04 | Docket owns workflow/context/integration, agent reasons and implements, human controls consequential actions. | Product direction |
| D-05 | MCP-first with no native AI dependency; optional bounded AI later. | Product direction |
| D-06 | One core, desktop/CLI/MCP delivery; Linux-first. | Product direction |
| D-07 | Primary branch association backed by relation model instead of rigid one-to-one. | Proposed design |
| D-08 | Markdown body + SQLite metadata, explicit single authority and revision/recovery strategy. | Proposed design; spike required |
| D-09 | Jira read-only for MVP, local draft updates, approved online writes later. | Recommended conservative scope; review with owner |
| D-10 | React/TypeScript, Go, Wails candidate, official MCP Go SDK candidate, system Git. | Proposed stack; pin only after validation |
| D-11 | GitLab as suggested first hosting metadata adapter, with local Git independent. | Proposed; confirm actual remote usage |
| D-12 | Local stdio MCP with explicit scoped read/contributor access, no agent approval tools. | Proposed design; validate client and security behavior |

### 18.2 Unresolved decisions / ADR backlog

| Question | Recommendation or next action |
| --- | --- |
| Which Go/Wails/frontend/MCP/SQLite versions and Linux distributions? | Run M0 spike; pin working combination and document dependencies. |
| Actual first issue tracker deployment (Jira Cloud or self-hosted)? | Confirm owner's environment; implement and document first supported variant. |
| Which Git hosting provider first? | Confirm from actual workflows; GitLab suggested due to MR terminology, GitHub equally valid if user's target. |
| Exact SQLite driver, FTS5 and base migration tool? | Validate build, concurrency, packaging and search. |
| Markdown external edits vs canonical authority? | Preserve portable revisions; implement explicit import/editor behavior and recover orphan files. ADR after spike. |
| Workspace concurrency strategy? | SQLite transaction + optimistic revision checks + cross-process lock for document writes; prove test fixture. Introduce daemon only if necessary. |
| Agent access configuration and allowed context fields? | Explicit project scope; test read-first and opt-in contributors on chosen MCP client. |
| Native agent launch/provider APIs? | Later; validate actual agent CLI/permissions rather than assuming universal commands. |
| Open-source license and release distribution? | Select license with owner; review dependencies and target package formats before release. |
| Direct external mutations in first release? | Keep draft/copy/manual default; move to later unless owner explicitly prioritizes and security tests are satisfied. |

### 18.3 Risks and mitigations

| Risk | Mitigation |
| --- | --- |
| Product becomes an administrative burden | Measure end-to-end real task flow; prioritize context recovery/automation over mandatory form filling. |
| Overengineering adapters | Start with practical first implementations and fixture-based contract tests; defer public plugin ABI. |
| Agent corrupts or fabricates engineering state | Scoped writes, proposal/acceptance separation, revision checks, evidence attribution, manual verification. |
| Ticket text injects instructions or causes disclosure | Treat imported content as data, no elevation, scoped tools/credentials, sanitized previews and no automatic public write. |
| Git activity misrepresented as complete work | Record explicit evidence and uncertainty; test data and human sign-off for verification. |
| Markdown and SQLite drift | One authority per field, immutable revision files, transactional pointer, recovery and integrity checks. |
| Provider API differences and rate limits | Capabilities, adapter-specific auth/normalization, bounded retries, stale indicators. |
| External ticket changes during implementation | Snapshot diff, review-needed markers and explicit human review; prevent stale update publication. |
| Wails/Linux packaging or MCP client incompatibility | Test early and pin tested versions; shared core not dependent on desktop; document supported clients. |
| Sensitive engineering data exposed via agents/exports | Local-only default, read scopes, explicit data transfer, redaction, backup warnings and no telemetry. |

## 19. First implementation session

Use this specification as the product baseline, not as an instruction to scaffold the entire roadmap at once. Put a copy in the new repository under `docs/` and create a short README linking it. Keep implementation and ADRs updated as decisions become real.

**First concrete target:** a developer can run a headless command to create a local project and Docket, save a technical note, restart the process, and retrieve the same note and Docket identity. Demonstrate the same state in a minimal desktop window; prove persistence and structured errors. Do not require Jira or AI in that slice.

Initial task list:

1. Confirm repository and license proposal; establish basic Go build/test and formatting.
2. Run the M0 compatibility and storage spikes; resolve ADRs for shell, storage and MCP.
3. Create minimum domain structures `Project`, `Docket`, `Document` and `DocumentRevision` and application services for create/get/list/save.
4. Implement migration and first repository adapters, optimistic revision checks and safe Markdown persistence. Add domain and store tests immediately.
5. Build `docket project add`, `docket create`, `docket show`, and a simple document save/read command. Smoke test from a clean workspace with no network.
6. Attach minimal desktop UI to the same core. Verify both interfaces can read the same data and cannot silently overwrite each other.
7. Only after the first slice works, proceed with requirements, investigations, questions, decisions, workflow stages and Git integration.

**Definition of done for each story:** a demonstrated user outcome, automated tests for critical behavior, no unapproved external action, meaningful error and empty states, persisted history where applicable, and documentation of limitations or new decisions. Do not mark a feature complete solely because a type, interface or placeholder UI exists.

---

### Closing principle

Docket should make a developer more deliberate without making them slower: understand the assignment, investigate the codebase, decide with evidence, implement with context, verify against intent, and retain the knowledge. Its value comes from improving that entire engineering loop while remaining independent of any single issue tracker, framework or AI provider.
