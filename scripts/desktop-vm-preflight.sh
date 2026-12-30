#!/usr/bin/env bash
# Run inside the VM's logged-in desktop, as the non-root desktop user.
set -euo pipefail

if [[ $# != 1 || ! -x $1 ]]; then
    printf 'Usage: bash %s PATH_TO_NATIVE_WEBKIT_PROBE\n' "$0" >&2
    exit 2
fi
if [[ $EUID == 0 || ( -z ${DISPLAY:-} && -z ${WAYLAND_DISPLAY:-} ) ]]; then
    echo 'Run as a non-root user inside the graphical session.' >&2
    exit 2
fi
for tool in dpkg-query bwrap timeout grep; do
    command -v "$tool" >/dev/null || { printf 'Missing runtime tool: %s\n' "$tool" >&2; exit 1; }
done

printf 'Kernel: %s\nArchitecture: %s\nSession: %s\n' \
    "$(uname -r)" "$(uname -m)" "${XDG_SESSION_TYPE:-unknown}"
dpkg-query -W -f='${Package} ${Version}\n' libgtk-4-1 libwebkitgtk-6.0-4 bubblewrap

echo 'Checking Bubblewrap user namespace support...'
timeout 15s bwrap --unshare-user --uid 0 --gid 0 --ro-bind / / true

echo 'Opening the native WebKit probe...'
probe_log=$(timeout 20s "$1") || {
    printf '%s\nNative WebKit probe did not pass.\n' "$probe_log" >&2
    exit 1
}
printf '%s\n' "$probe_log"
grep -Fxq native-webkit-load-finished <<< "$probe_log"
echo 'Native load event verified. Confirm visible text and complete the Docket walkthrough.'
