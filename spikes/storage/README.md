# M0 storage spike (Docket §§12, 16)

**Recommendation: keep Markdown bodies and SQLite metadata as separate authorities for the M1 local Linux slice.** Use the CGO-free `modernc.org/sqlite` candidate with WAL, `synchronous=FULL`, connection-local foreign keys and busy timeout, and a bounded workspace `flock` around migrations and cross-store writes. This fixture does not justify a daemon or a switch to SQLite-authoritative bodies. Pin or refresh the driver after testing the actual release toolchain and target filesystem.

## Run and evidence

From the repository root:

```sh
cd spikes/storage
CGO_ENABLED=0 go test -mod=readonly -count=1 -v ./...
```

Linux/amd64, Go `go1.27.4`, `modernc.org/sqlite v1.34.4`, embedded SQLite `3.46.0`. No system SQLite or CGO is required. The suite checks:

- WAL and independent connection settings, foreign-key rejection, atomic initial migration and rollback, reopen, and refusal of newer schema versions.
- Two actual processes: one holds the workspace lock while another times out; the first saves and the stale writer gets expected/actual revision information. A separate SQLite writer holds an uncommitted transaction while a WAL reader sees the committed state; a competing SQL write returns `SQLITE_BUSY` after approximately 200 ms.
- A child receives `SIGKILL` after staging, after file publication, inside the SQL transaction, and after commit before manifest cleanup. On reopen, the first three leave the old revision, audit, and search intact and report the unsaved bytes; retrying does not consume them. The post-commit crash exposes the new revision, audit entry and index, without reporting a false orphan.
- Missing and changed revision files are reported. Reads reject a bad current revision; a failed FTS rebuild rolls back and leaves the old derived index intact. FTS5 tests exercise literal token phrases (not substring matching), project/Docket filters, committed-content replacement, and rebuild from Markdown.

## Protocol and limits

Under one advisory lock, check the base revision, durably publish an operation manifest, stage read-only Markdown, flush it, rename it within the same directory, and sync the directory. Then commit the pointer, scope metadata on creation, revision hash/path, audit entry, and derived FTS change together. Unique file names let a retry use the same logical revision number without overwriting an orphan. Manifest cleanup after commit is best effort. Inspection verifies committed history and distinguishes unsaved artifacts from leftover committed manifests. It never promotes or deletes unsaved content; a caller can reconcile the reported bytes as a new edit.

This is a disposable, trusted, local Linux workspace fixture, not a workspace format or security boundary. All writers must honor the same lock; an out-of-band SQL writer is used only to exercise busy behavior. Process kills do not prove power-loss durability. The fixture does not qualify network filesystems, newly provisioned workspace ancestor durability, non-Linux locking, target distro packaging, or tamper resistance. Search is derived and can remain stale until integrity issues are addressed; the spike deliberately fails setup without FTS5 rather than silently changing search semantics. If a supported build lacks FTS5, qualify a basic-search fallback before shipping that build.

Before shipping, qualify the workspace on target filesystems, add an explicit recovery/import UI and integrity handling, and test a coherent SQLite snapshot plus immutable Markdown backup/restore with search rebuild (§12.3 / M1–M2). No backup, export, retention, desktop, CLI, or MCP integration is implemented here.
