# Use Docket with Codex CLI

Build `bin/docket` and create a project in an existing workspace. Use absolute
paths in Codex configuration and replace the project ID:

```toml
[mcp_servers.docket]
command = "/path/to/docket/bin/docket"
args = ["--workspace", "/path/to/workspace", "mcp", "serve", "--project", "PROJECT_ID"]
```

The server is read-only by default and project-scoped. It exposes `list_dockets`,
`show_docket`, and `get_docket_context`. Note and spec previews are omitted
unless requested and are capped at 8 KiB each. There are no approval,
shell, arbitrary file, or publication tools.

For a project where note editing is explicitly authorized, append
`"--contributor", "--actor", "codex-local"` to `args`. This exposes exactly one
additional tool, `save_docket_note`. It requires the current revision (or `0`
for a new note) and a unique idempotency key. Retry an identical request with
the same key; use a fresh key for a different edit. A stale revision is
rejected, and the tool cannot modify specs, accept decisions or post externally.
The actor string labels local audit records; it is not strong authentication.
Use regular interactive approval when enabling this tool on real workspaces.

Clients that support MCP resources can discover the scoped project context
and Docket sections for requirements, specifications, decisions, plans, and
verification. Clients that support MCP prompts can request `investigate`,
`design`, `implement`, `review`, `resume`, or `deliver` with a Docket ID.
Prompts contain instructions, not stored task text. SDK tests cover discovery,
scope, and payload bounds; the Codex CLI smoke tests below exercised tools only.

Only enable it for a project whose metadata and document previews you are
allowed to share with your Codex model provider. Starting the server itself
does not make network requests; a Codex turn can send returned context to its
provider. Keep your normal interactive approval settings for real work.

The first real-client check on Codex CLI 0.179.0 used a synthetic workspace,
ephemeral configuration, a read-only command sandbox, and an approval override
limited to `list_dockets`. The completed MCP event returned the expected
synthetic Docket title. Scope denial and preview limits are exercised in SDK
tests; no real project content was used for this check.

A second Codex CLI smoke used an isolated synthetic workspace and authorized
only `save_docket_note`. An independent Docket CLI invocation read back the
exact body at revision 1. Automated tests cover stale writes, cross-project
denial, and durable retries; they do not replace review of real agent use.
