# Stage 1 workspace service

All interfaces should use `workspace.Open(ctx, root)` and close the returned
`*workspace.Store` when done. The caller picks the root (including any XDG
default). Keep the workspace private and on a local filesystem; this is not
isolation from another application running as the same user. Linux is the
validated platform.

- `CreateProject(ctx, name)` and `ReadProject(ctx, id)` return `Project`.
- `CreateDocket(ctx, projectID, name)` and `ReadDocket(ctx, id)` return `Docket`.
- `SaveDocument(ctx, ownerID, kind, expected, body)` returns `Document`.
  Owners are either record type; `Note` and `Spec` each have their own history.
  Pass `0` to create or the loaded revision to save an edit. Use `errors.As`
  with `*ConflictError` for the current revision on a stale edit.
- `ReadDocument(ctx, ownerID, kind)` and
  `ReadRevision(ctx, ownerID, kind, revision)` return hash-verified `Document`.
- `Verify(ctx)` checks SQLite, foreign keys, audit coverage, and historical
  bodies. It reports a count and up to 100 unreferenced bodies without editing
  them. Copy the desired Markdown out and explicitly save it against a fresh
  revision; a `.stage` file may be incomplete.
- `store.Backup(ctx, newDir)` creates a directory bundle.
  `workspace.Restore(ctx, bundleDir, newDir)` restores it for normal `Open`.
  Destination parents must exist; do not open or relocate the destination
  during copying. Failed copies may leave partial directories; retry at a new
  path. A bundle is not a live workspace and should not be edited.

SQLite is authoritative for ownership, history membership, and audit. The
highest committed revision is current; there is no separate pointer to become
inconsistent. The application ID and schema version guard initialization; no
legacy migration is provided. One `BEGIN IMMEDIATE` writer reservation
coordinates all services across processes, including verification and backup.
WAL keeps readers independent, foreign keys are enabled per connection, and
lock contention has a 750 ms SQLite busy timeout without unbounded retries.

Each save creates a fresh attempt directory, syncs the staged Markdown, renames
it in place, and syncs its directory chain before committing revision metadata
and audit. An interrupted attempt is never reused. Backup uses `VACUUM INTO`
while holding the writer reservation, and copies only referenced, verified
bodies. Recovery files, WAL sidecars, and arbitrary workspace files are not
part of the bundle. These guarantees assume the filesystem honors sync; tests
cover process interruption, not power loss or network filesystems.
