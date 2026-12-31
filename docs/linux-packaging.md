# Linux amd64 packaging

Build on native Linux x86-64 with Git, Go (at least the version in `go.mod`),
GNU coreutils and tar, gzip, binutils (`readelf`), a C compiler, `pkg-config`,
and GTK4 development files. On Ubuntu 24.04 the native build packages are
`build-essential pkg-config libgtk-4-dev binutils`. No WebKitGTK, JavaScriptCore,
or graphical session is needed to build. Go modules must already be cached or
available from the configured Go module proxy; the installed Go toolchain is
used without an automatic toolchain download.

Run `./scripts/check.sh` from the integrated working tree. It runs race-enabled
Go tests, `go vet`, and CLI tests with cgo off. This is not an offline product
walkthrough or a guest test.

## Build and verify

```sh
./scripts/package-linux-amd64.sh
./scripts/package-linux-amd64.sh --release-candidate
```

These are separate local runs. The default is **qualification**. It permits
missing license or dependency notices for internal testing and names the
artifacts accordingly; do not distribute those artifacts. A release candidate
requires nonempty `LICENSE` and `THIRD_PARTY_NOTICES` files in the source
commit. The script checks their presence, not their legal completeness or
correctness. A release candidate is not an approved release. Finish the
license/dependency review and obtain explicit release approval before
publishing. The scripts never publish.

Both builds require committed `go.mod`, `go.sum`, `cmd/docket` and
`cmd/docket-gtk`. The script snapshots `HEAD` with `git archive` (so Git archive
attributes apply); run it from a trusted checkout and keep required input out
of `export-ignore`. Uncommitted changes and local `go.work` are not build
inputs. Snapshot symlinks are rejected; keep first-party build inputs in the
commit and do not use out-of-tree local module replacements or submodules as
build inputs. The invoking script itself runs from the working tree: for a
release candidate use the reviewed script from the same commit. The output
directory defaults to `dist/docket-linux-amd64-<mode>-<full-commit>` under the
repository. Pass a new directory path as the final argument to choose another
location. Existing output directories are not overwritten.

From that directory:

```sh
sha256sum -c SHA256SUMS
tar -xzf docket-linux-amd64-cli-qualification.tar.gz
tar -xzf docket-linux-amd64-gtk4-qualification.tar.gz
```

Use the corresponding `release-candidate` names when qualifying a candidate.
Both archives include `BUILD-INFO.txt` with source commit/time, target, mode,
and Go version; the desktop archive also records the C compiler and build-time
GTK version. The only other payloads are the executable and any applicable
committed license/notices. No workspace data, histories, caches, or source
checkout are copied into the package. Checksums detect corruption but are not
signatures and do not authenticate provenance.

- `cli/docket` targets baseline amd64 with cgo off. The script checks that it
  has neither an ELF interpreter nor shared library dependencies.
- `gtk4/docket-gtk` links to system GTK4. Run it from a graphical login with
  compatible GTK4 and native runtime libraries (on Ubuntu 24.04 start with
  `libgtk-4-1`). Build on the oldest supported distro baseline; a newer build
  host may link against newer glibc or GTK symbols. The desktop ELF check
  confirms direct GTK4 linkage and excludes direct WebKit/JavaScriptCore
  linkage; it is not a transitive library audit.

Archive ordering, timestamps, owners and gzip headers are normalized, and
Go builds use `-trimpath`. Reproducibility across different Go, system
toolchains, libraries and build environments is not guaranteed.

## Clean-guest qualification

On the designated Ubuntu 24.04 Desktop amd64 KVM guest with its stock security
settings, verify the checksums before extracting, then use the extracted
executables rather than source-tree builds. Perform the offline CLI and
desktop interoperability walkthroughs and the separate real Codex CLI MCP
walkthrough from the [rebuild plan](rebuild.md). Record the artifact checksums,
guest/runtime versions and observed results. Packaging success alone does not
pass any of these gates.
