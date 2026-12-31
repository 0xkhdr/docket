# Desktop architecture and qualification

**Recommendation:** Keep the existing Wails shell until a clean graphical
Ubuntu VM can test it. The development laptop is no longer the desktop
release reference. It remains useful for optional compatibility reports.

## Reproducible reference environment

1. Provision a disposable Ubuntu 24.04 Desktop amd64 VM from a recorded image
   revision. Use its stock kernel, graphical session, and security policies.
   Record image checksum, package versions, Go version, display backend, and
   Docket commit. Pin the base for reproducibility and refresh it deliberately
   to test security updates.
2. Build the separate headless and GTK4 desktop archives in hosted CI; install
   those exact artifacts in the VM and verify their checksums. The runtime VM
   should not need a compiler, Go, or GTK development headers.
3. Run the native WebKit probe in the graphical user session before running
   Docket. The current hosted Xvfb runner's UID-map error is not evidence
   against Docket or Wails. Preserve sandboxing in the VM. Build the probe
   alongside the archives or on a separate build host, so the runtime VM
   only needs runtime packages.
4. Use a fresh workspace with synthetic data. Require visible rendering and
   working frontend bindings, then create a project and Docket, save a note,
   reopen it after restart, change it from the CLI, and verify that an older
   desktop draft is rejected and stays in the editor. Exercise search and
   record the display backend rather than claiming support for every backend.
5. Once the manual baseline passes, automate the same contract on a private,
   disposable runner using AT-SPI or equivalent desktop accessibility tooling.
   Browser-only tests help validate the frontend but do not qualify Wails
   bindings or the native window. Keep this
   separate from pull-request builds. Never run untrusted fork jobs on a
   privileged or persistent self-hosted runner.

## Keep or replace the shell

- **Keep Wails/GTK4** if the stock VM passes the packaged workflow. Keep
  workspace and permission rules in Go; the desktop shell should only render
  state and call narrow services. Improve the frontend incrementally, rather
  than rewriting working bindings and storage.
- **Evaluate a replacement only if** the required Linux runtime still fails
  on a clean, supported VM and the failure cannot be resolved with supported
  configuration or dependency updates. A time-boxed Electron prototype can
  compare a bundled Chromium runtime on the same VM and run the same acceptance
  contract. Bundling Chromium changes the dependency and update burden; it
  does not eliminate Linux runtime dependencies or sandbox qualification.
- If a prototype wins, replace only the desktop adapter. Keep CLI, MCP, the
  Go workspace, and the storage format. Use a narrow local IPC boundary, no
  arbitrary shell/file API, no remote renderer content, and a sandboxed renderer.
  Qualify installation, restart, stale edits, accessibility and update policy
  before switching.

No VM has been provisioned and no shell replacement has been approved by
this document. A passing archive build is not graphical acceptance.

## VM handoff

Prepare the following from a single committed revision on an approved Ubuntu
24.04 build host: the two archives and SHA-256 sidecars from
`scripts/package-linux.sh`, and the native probe binary:

```sh
cc -Wall -Wextra -Werror spikes/desktop/native/webkit-probe.c \
  -o bin/docket-native-webkit-probe $(pkg-config --cflags --libs gtk4 webkitgtk-6.0)
```

Transfer them through an approved private channel. This repository is public;
the build workflow intentionally does not upload qualification binaries as
public artifacts. If using a hosted CI build, transfer the outputs only by an
approved artifact mechanism, then use those exact bytes for qualification.

On a fresh Ubuntu 24.04 Desktop VM, supply the runtime packages `libgtk-4-1`,
`libwebkitgtk-6.0-4`, and `bubblewrap` from the distribution. In the logged-in
graphical session, verify the archive checksums before extracting. Run
`bash scripts/desktop-vm-preflight.sh ./docket-native-webkit-probe`; confirm
the native window visibly says **Native WebKit loaded**, then run the
[desktop/CLI walkthrough](../cmd/docket-desktop/README.md#check-desktop-and-cli-interoperability)
using the extracted executables. Record build commit, image revision, display
backend, probe output, and the outcome of each walkthrough step. No software
needs to be installed on the development laptop.

## First clean KVM result

The signed Ubuntu 24.04.4 Desktop amd64 ISO passed checksum verification and
booted into the live desktop under KVM with no host disks attached. The guest
reported kernel `6.17.0-14-generic`, X11, GTK `4.14.5+ds-0ubuntu0.7`,
WebKitGTK `2.50.4-0ubuntu0.24.04.1`, and Bubblewrap `0.9.0-1ubuntu0.1`.

The standalone Bubblewrap preflight failed with `Creating new namespace
failed: Permission denied`. Running the native WebKit probe separately
confirmed that WebKit's own Bubblewrap call was also denied and its D-Bus
proxy could not launch. This is a clean-guest failure below Wails, not a
packaged Docket interaction result. No guest or host security policies were
changed.

The guest's own kernel audit log identifies AppArmor as the denying policy:
`operation="userns_create"`, `profile="unconfined"`, `comm="bwrap"`, and
`info="Userns create restricted - failed to find unprivileged_userns profile"`.
This confirms the cause of the native probe failure **in the guest**, not the
cause of the original laptop white window.

The live guest has AppArmor `4.0.1really4.0.1-0ubuntu0.24.04.5` and no
`/etc/apparmor.d/*bwrap*` entries. The ThinkPad host has a separate Bubblewrap
profile entry, so the host audit log is not a substitute for the guest log.
Do not copy the host policy into the guest: qualify the distribution's
supported installation path first.

The next qualification step is to compare supported Ubuntu installation paths
and distro-provided policies. If a Docket-specific policy is needed, review it
as part of the package before installing it in the disposable guest. Do not
disable the WebKit sandbox or relax system-wide user-namespace restrictions.

## Installed and updated KVM guest

The normal Ubuntu installation booted from `/dev/vda2` (ext4), not the live
overlay. With GTK `4.14.5+ds-0ubuntu0.7`, WebKitGTK
`2.52.6-0ubuntu0.24.04.1`, and Bubblewrap `0.9.0-1ubuntu0.3`, the native
Wayland probe failed at `bwrap: setting up uid map: Permission denied`.
Unlike the live guest, the installed guest's audit log shows that AppArmor
did transition Bubblewrap to `unprivileged_userns`. It then denied Bubblewrap's
write to `/proc/<pid>/uid_map` and logged a capability denial. The issue is
therefore not simply a missing generic fallback profile on installed Ubuntu.

Ubuntu Noble's `apparmor-profiles` package includes
`/usr/share/apparmor/extra-profiles/bwrap-userns-restrict`. The package
listing shows it is shipped as an extra profile, not directly under
`/etc/apparmor.d/`. This is a candidate for review, not a validated fix.
The host's differently packaged profile comes from `elementary-default-settings`;
do not copy it into the guest. No profile was installed or activated.

### Optional Ubuntu profile review

The Noble `apparmor-profiles` package version
`4.0.1really4.0.1-0ubuntu0.24.04.9` ships the profile disabled by default.
It attaches to `/usr/bin/bwrap`, not to Docket. It grants Bubblewrap broad
permissions, including user namespaces, capabilities, mount, and file access.
Its stacked child profile explicitly denies capabilities. Activating it does
not disable WebKit's sandbox or change the kernel-wide restriction, but it
does change policy for other callers of Bubblewrap on the same system.
Do not make it a default Docket installation requirement without a
distribution support and security review. A test in the disposable VM would
diagnose compatibility only, not qualify a stock Ubuntu deployment.

### Electron comparison

The official Electron `45.8.3` Linux amd64 archive passed its published
SHA-256 check on the host and again in the installed Ubuntu guest. The unpacked
runtime aborted before opening a window: it found `chrome-sandbox`, but the
setuid helper was not configured for this unprivileged installation. The
probe did not render, and no renderer-readiness event was observed.

This result rules out the unpacked Electron archive as a drop-in fix on the
tested stock guest. It does not rule out an explicitly reviewed installer
or other supported packaging. No setuid helper, AppArmor exemption, or
sandbox-disabling switch was used. Before porting the desktop to Electron,
compare either a supported sandboxed installation path or a minimal native
GTK UI that does not depend on a browser engine.

### Native GTK4 comparison

The `spikes/desktop/native/gtk-probe.c` app built with `-Wall -Wextra -Werror`
against GTK4 alone. In the same installed Ubuntu VM it displayed readable
widgets, accepted keyboard input, and updated the result label when the
button was activated. The terminal emitted `native-gtk4-interaction-passed`.
No browser engine, privileged helper, or policy change was used.

This qualifies native widget rendering and input, not the Docket workflow.
The next native slice should use the existing Go workspace services for
project and Docket selection plus a note editor, and must pass the same
GUI/CLI reopen and stale-save checks before replacing Wails.

The first native editor is available as `go build -tags gtk4 ./cmd/docket-gtk`
on Linux with GTK4 development headers. Use `--workspace DIR` to select an
existing project and Docket in the app, or pass `--docket ID` to open directly.
In the installed Ubuntu VM, the earlier direct-open build of
the editor saved a note, the CLI read its exact body and advanced it from
revision 2 to revision 3, and a stale GUI save was rejected while the typed
draft remained visible. This build directly calls the Go workspace service.
The picker in the `38111e2` archive passed graphical validation: the archive
checksum matched in the guest, and opening the selected Docket showed the
existing CLI-written note. The `6928d92` archive also passed its checksum in
the guest, and a search for `orchard marker` returned the Docket whose note,
not title, contained that text. Opening the result showed the exact note
at revision 1. The repeat save/restart/stale-edit sequence was not completed
on that archive. Full packaged acceptance and the shell decision remain open.
