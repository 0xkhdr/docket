# Local Git observation

Call `Observe(ctx, registeredRoot)` with an absolute path from the application's
trusted worktree registry. Do not pass an arbitrary request path. System `git`
must resolve to an absolute executable on the application's trusted `PATH`.
The result contains the canonical worktree and Git metadata paths, branch/HEAD
state, and staged, unstaged and untracked paths as reported by Git porcelain v2.
Use `Dirty()` for the presence of reported changes. Rename and copy records
retain both paths; strings contain raw Git path bytes and may not be valid UTF-8.
Escape or otherwise encode them as needed at UI and serialization boundaries.

Use `Generic` explicitly, or call `DetectProfile` with bounded, authorized
`composer.json` bytes from the caller's chosen repository view. A direct runtime
declaration of `laravel/framework` enables Laravel hints; this does not check
what is installed. Pass `nil` for an absent manifest. `Profile.Hint` classifies
both ends of a rename without opening either path. Neither status nor hints
establish that requirements are met or that any verification ran.

## Boundaries

- A regular `.git` directory and standard linked worktree pointers are supported.
  Bare roots, arbitrary separate Git directories, repository discovery from a
  descendant, and malformed or mismatched pointers are not.
- The runner uses a sanitized environment, explicit argv, a five-second context
  budget, and a 4 MiB cap per subprocess stream. Over-budget output is an error,
  not a partial list. The deadline controls Git subprocesses; it cannot
  interrupt a blocked filesystem metadata call in Go.
- Local configuration is checked against an allowlist before status. Global and
  system configuration are not read. Includes, filters, executable diff/hooks,
  active fsmonitor, partial clone configuration, object alternates, sparse
  checkout and split/shared indexes are outside the supported subset. Other
  unreviewed local keys are rejected even when harmless.
- Status uses no optional locks and does not inspect submodule checkouts.
  Staged gitlink changes are supplemented from a parent-only cached diff as
  individual paths (without rename pairing for omitted gitlinks). Otherwise
  status follows Git's normal ignore rules and rename heuristics, not a
  filesystem inventory. It does not return history, remote state, or upstream
  divergence.
- A result is a local sample, not a transaction. The checks assume trusted Git,
  a trusted local filesystem and no hostile or concurrent metadata replacement.
