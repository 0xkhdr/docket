# Linux packaging for internal qualification

Build two independent native Linux tarballs: `headless` contains `docket`
(including its MCP stdio command); `desktop` contains `docket-desktop`, the
Wails production build using GTK4 and WebKitGTK 6.0. These are local qualification
artifacts, not distro packages or production releases. No license or
redistribution permission is assumed. Do not publish the artifacts.

## Prerequisites

- Linux, Bash, Git, GNU tar, gzip, and GNU coreutils (`mktemp`, `sha256sum`,
  etc.). Supply the Go toolchain required by the committed `go.mod` files
  (`go1.27.4` for the qualification baseline) on `PATH`. The script uses the
  local toolchain and does not auto-download another one. Go needs its default
  module cache populated or access to download the pinned dependencies.
- Headless builds with CGO disabled; no C compiler, GTK, or WebKit is needed.
- Desktop also needs GCC, a native linker, `pkg-config`, and development
  headers and libraries discoverable as `gtk4` and `webkitgtk-6.0`. Check with
  `pkg-config --modversion gtk4 webkitgtk-6.0`. The frontend is embedded; Node
  is not needed. To run the desktop binary, the host needs a graphical session
  and compatible shared libraries, including GTK4 and WebKitGTK 6.0. They are
  not bundled. `readelf -d` can show direct shared-library dependencies without
  running the binary.
- Use an existing writable output parent and allow space in `${TMPDIR:-/tmp}`
  for a separate staging directory. Python 3 and Git are needed for the
  headless workflow smoke tests.

The procedure neither installs system packages nor publishes anything.

## Build

From the repository root, use a new output parent:

```bash
out=$(mktemp -d)
headless=$(bash scripts/package-linux.sh headless "$out")
desktop=$(bash scripts/package-linux.sh desktop "$out")
```

Either invocation can run on its own. The script captures `HEAD` once and
builds from its Git archive, not from the live checkout or index. Untracked
files and staged or unstaged source edits are excluded. Check `git rev-parse HEAD`
before running if you intend to qualify a particular commit. The script prints
the new deliverable directory on stdout on success and the build staging path
on stderr. Every run creates fresh directories; it never replaces an earlier
deliverable and does not remove staging, even on failure.

Each deliverable directory holds one `docket-<variant>-linux-<arch>-<commit>.tar.gz`
and its `.sha256` sidecar. The archive holds an executable and `BUILD-INFO.txt`
under one versioned directory. `BUILD-INFO.txt` records the full source commit,
commit timestamp, target, variant, and Go version; desktop also records the GCC,
GTK4, and WebKitGTK versions. This is commit provenance, not a release version
or a signature.

The builds use read-only module resolution, trim build paths, and ignore
per-user Go configuration and workspace overlays. Archive order, modes,
ownership, and timestamps are normalized; gzip omits its name and timestamp.
Expect byte-identical rebuilds with the same commit, architecture, toolchain,
dependency inputs, and archive tools. For desktop, match the native compiler,
linker, headers, and libraries as well; reproducibility across different Linux
distributions or toolchain versions is not claimed.

## Verify locally

Check each sidecar from its deliverable directory and inspect both archives
before extraction. These directories each contain exactly one archive and
sidecar.

```bash
(cd "$headless" && sha256sum -c -- *.sha256 && tar -tvzf ./*.tar.gz)
(cd "$desktop" && sha256sum -c -- *.sha256 && tar -tvzf ./*.tar.gz)
```

Stop if either fails. Expect just the versioned directory, `BUILD-INFO.txt`,
and the variant's executable. Checksums detect changes relative to the
sidecar; they do not authenticate the source. Extract the headless archive
into a fresh directory and test the extracted binary, not a checkout build:

```bash
smoke=$(mktemp -d)
tar -xzf "$headless"/*.tar.gz -C "$smoke"
cat "$smoke"/*/BUILD-INFO.txt
bin=("$smoke"/*/docket)
"${bin[0]}" --help
python3 tests/headless_documents.py "${bin[0]}"
python3 tests/headless_decisions.py "${bin[0]}"
```

Use the smoke tests from the packaged source revision. They use disposable
workspaces and do not require Jira credentials. To check reproducibility,
repeat the build commands without changing `HEAD` or the toolchain and use
`cmp` on the corresponding archives and sidecars in the newly printed
directories.

On the local Linux amd64 qualification host, both variants built from
`6fbb905`, passed checksum and archive inspection, and matched repeat builds
using separate Go build caches. The extracted headless binary passed `--help`
and both workflow tests. The desktop artifact was inspected for GTK4 and
WebKitGTK 6.0 linkage only. The [known WebKit load failure](delivery.md#repeat-the-linux-desktop-probe)
still blocks desktop runtime qualification; a successful link or a native
window alone does not qualify it.
