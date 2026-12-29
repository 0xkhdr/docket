# Local workspace storage

SQLite is authoritative for project and Docket metadata, activity, and the current revision pointer. Markdown files are authoritative for document bodies. The database records the relative path and SHA-256 digest of each committed revision. Reads verify that digest rather than trusting an edited file.

## Write and recovery contract

An immediate SQLite transaction reserves the workspace writer. The save checks the expected revision, writes the Markdown to a unique attempt directory, flushes it, renames it within that directory, and flushes the relevant directories. Only then does the SQLite transaction insert the revision, advance the pointer, and record activity. A failed commit discards the underlying connection if SQLite might still hold the transaction open.

Each attempt uses a unique path. A retry cannot overwrite an abandoned attempt at the same logical revision. `document recoverable` reports staged Markdown and published Markdown that SQLite does not reference. Inspection neither promotes nor deletes anything. A staged file may be incomplete. Manually inspect it and save the desired text against the current revision.

The product uses SQLite's existing journal mode and one immediate transaction for coordination rather than the spike's WAL plus a separate advisory lock. This keeps a single writer reservation and avoids a second lock protocol. Reconsider WAL only after measuring read/write contention and testing backup and recovery with it.

## Workspace boundary

Read-only CLI queries open an existing workspace without initializing or migrating it. Writable opens recognize the Docket application identifier and validate legacy databases before migration. New database files are private; Docket does not change permissions on an existing user directory.

Use a local filesystem and keep workspace directories private. Revision files are not a substitute for operating-system isolation from other processes running as the same user. Do not edit or rearrange files under the workspace by hand.

Product tests cover migration, failed commit handling, interrupted publication via an injected transaction failure, and competing CLI writers. The separate storage spike exercises forced process exit. Neither proves durability after power loss or qualifies network filesystems.

Run `docket --workspace DIR verify` to check SQLite integrity, foreign keys,
and every committed Markdown revision. It opens the workspace read-only and
lists up to 100 recoverable paths without deleting or promoting them. Run it
while the workspace is idle for an accurate list of unfinished saves.
