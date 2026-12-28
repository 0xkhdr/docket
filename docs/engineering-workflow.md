# Engineering workflow delivery sequence

The [product specification](Docket%20-%20Product%20Specification%20and%20Implementation%20Plan.md) defines the M2 exit criterion. Validate each operation through the headless interface before adding it to desktop or MCP. These are implementation and acceptance plans, not completed features.

1. **Decisions and authority.** Propose and revise a decision using its expected version. An explicit local human approval records the exact accepted revision; ordinary edits and status changes cannot approve a decision. After acceptance, a replacement must be a separate decision. CLI confirmation is a local interaction guard, not proof of identity against a process running as the same user.
2. **Requirements, findings, and questions.** Keep provenance on each record, use explicit lifecycle transitions, and make unanswered questions visible. Do not treat a finding as verified or a completed step as proof of a requirement. Reject cross-Docket references.
3. **Plan, activity, and resume.** Keep plan steps ordered and flat. Record successful mutations and their activity in one transaction. Resume is a deterministic view of current decisions, open questions, next actions, and blockers. It does not invent evidence or change workflow state.
4. **Portable backup and restore.** Snapshot the database and every committed document revision together. Validate before making a restore available, use a separate new destination, and never overwrite the backup or a live workspace. Keep uncommitted recovery artifacts distinct from committed history.

For each workflow, test missing records, stale revisions, invalid transitions, and audit rollback. Before enabling any MCP contributor action, test that agent tools cannot approve decisions, publish, or act outside their project. No approval is exposed through MCP.
