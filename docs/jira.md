# Jira Cloud read-only workflow

Jira Cloud is the first candidate, not a verified deployment. Docket only
issues HTTPS GET requests; updates to Jira are outside this workflow.

Supply `DOCKET_JIRA_SITE` (the site HTTPS origin), `DOCKET_JIRA_EMAIL`, and
`DOCKET_JIRA_TOKEN` to the process from your normal secret manager or a
temporary shell session. Do not put the token in command arguments, Git,
workspace configuration, or this documentation. Docket does not store these
values in the workspace. Environment variables are a development/session-only
option, not the planned OS credential-store integration.

With an existing local workspace and project:

```sh
./bin/docket --workspace ./my-workspace jira search 'project = EXAMPLE'
./bin/docket --workspace ./my-workspace jira import PROJECT_ID EXAMPLE-42
./bin/docket --workspace ./my-workspace jira show DOCKET_ID
./bin/docket --workspace ./my-workspace jira refresh DOCKET_ID
./bin/docket --workspace ./my-workspace jira history DOCKET_ID
./bin/docket --workspace ./my-workspace jira diff DOCKET_ID 1 2
./bin/docket --workspace ./my-workspace jira draft DOCKET_ID 'Local progress summary'
```

Repeated imports deduplicate by local project, Jira origin, and stable issue
ID. Refresh requires the originally imported origin and fetches by stable ID.
Changed source fields are retained in separate snapshots and flagged for review.
Refresh does not overwrite local Markdown or the Docket title. Local `show` and
`history`, `diff`, and `draft` require no Jira credentials or network access.
The draft is plain text for manual review and copying; Docket does not post it.

The client is tested on local TLS fixtures. A live walkthrough, custom fields,
and a graphical snapshot review remain pending.
