#!/bin/sh
set -eu
export LC_ALL=C
umask 022

usage() {
    echo "Usage: $0 [--qualification|--release-candidate] [NEW_OUTPUT_DIR]"
}
die() { printf 'package: %s\n' "$*" >&2; exit 1; }

mode=qualification
case "${1-}" in
    --qualification) shift ;;
    --release-candidate) mode=release-candidate; shift ;;
    -h|--help) usage; exit 0 ;;
    -*) usage >&2; exit 2 ;;
esac
[ "$#" -le 1 ] || { usage >&2; exit 2; }

for tool in git tar gzip mktemp sha256sum; do
    command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done
[ "$(uname -s)/$(uname -m)" = Linux/x86_64 ] || die "use a native Linux amd64 build host"

repo=$(git -C "$(dirname "$0")/.." rev-parse --show-toplevel)
commit=$(git -C "$repo" rev-parse --verify HEAD^{commit})
epoch=$(git -C "$repo" show -s --format=%ct "$commit")
prefix=docket-linux-amd64
output=${1:-"$repo/dist/$prefix-$mode-$commit"}

tmp=$(mktemp -d)
pending=
cleanup() {
    rm -rf -- "$tmp"
    if [ -n "$pending" ]; then rm -rf -- "$pending"; fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

# No live checkout files, untracked inputs, workspace override or .git dir
# enter this snapshot. Build and copy payloads only from the staging area.
mkdir -- "$tmp/src"
git -C "$repo" archive --format=tar "$commit" > "$tmp/source.tar"
tar -xf "$tmp/source.tar" -C "$tmp/src"
[ -z "$(find "$tmp/src" -type l -print -quit)" ] ||
    die "source snapshot contains a symlink; packaging requires self-contained regular files"
for input in go.mod go.sum cmd/docket cmd/docket-gtk; do
    [ -e "$tmp/src/$input" ] || die "$commit is missing $input; integrate and commit it before packaging"
done
for input in LICENSE THIRD_PARTY_NOTICES; do
    if [ -f "$tmp/src/$input" ] && [ -s "$tmp/src/$input" ]; then
        continue
    fi
    [ "$mode" = qualification ] || die "$commit needs a nonempty regular $input for a release candidate"
    printf 'package: qualification only; omitting missing or invalid %s\n' "$input" >&2
done

for tool in go cc pkg-config readelf; do
    command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done
gtk=$(pkg-config --modversion gtk4) || die "GTK4 development files are required (pkg-config gtk4)"
export GOOS=linux GOARCH=amd64 GOAMD64=v1 GOENV=off GOFLAGS= GOWORK=off GOTOOLCHAIN=local
export CC=cc PKG_CONFIG=pkg-config SOURCE_DATE_EPOCH="$epoch"

[ ! -e "$output" ] && [ ! -L "$output" ] || die "output already exists: $output"
parent=$(dirname -- "$output")
mkdir -p -- "$parent"
pending=$(mktemp -d -- "$parent/.docket-package.XXXXXXXX")
mkdir -- "$tmp/cli" "$tmp/gtk4"
(
    cd "$tmp/src"
    CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -o "$tmp/cli/docket" ./cmd/docket
    CGO_ENABLED=1 go build -mod=readonly -tags gtk -trimpath -buildvcs=false -o "$tmp/gtk4/docket-gtk" ./cmd/docket-gtk
)
readelf -l -d "$tmp/cli/docket" > "$tmp/cli.elf"
if grep -Eq 'INTERP|NEEDED' "$tmp/cli.elf"; then
    die "headless binary requires a dynamic loader or shared libraries"
fi
readelf -d "$tmp/gtk4/docket-gtk" > "$tmp/gtk4.elf"
grep -Eq 'NEEDED.*\[libgtk-4\.so(\.[^]]+)?\]' "$tmp/gtk4.elf" ||
    die "desktop binary does not link GTK4"
if grep -Eiq 'NEEDED.*(webkit|javascriptcore)' "$tmp/gtk4.elf"; then
    die "desktop binary links WebKit or JavaScriptCore"
fi

for kind in cli gtk4; do
    payload=$tmp/$kind
    for input in LICENSE THIRD_PARTY_NOTICES; do
        if [ -f "$tmp/src/$input" ] && [ -s "$tmp/src/$input" ]; then
            cp -- "$tmp/src/$input" "$payload/$input"
            chmod 644 -- "$payload/$input"
        fi
    done
    {
        printf 'artifact_kind=%s\nstatus=%s\nsource_commit=%s\nsource_date_epoch=%s\ntarget=linux/amd64/v1\n' \
            "$kind" "$mode" "$commit" "$epoch"
        go version
        if [ "$kind" = gtk4 ]; then
            printf 'cgo=1\ngtk4_build_version=%s\n' "$gtk"
            cc --version
        else
            printf 'cgo=0\n'
        fi
    } > "$payload/BUILD-INFO.txt"

    # Separate tar and gzip so failure in either is fatal under POSIX sh.
    archive=$prefix-$kind-$mode.tar.gz
    tar --sort=name --format=gnu --mtime="@$epoch" --owner=0 --group=0 \
        --numeric-owner --mode='u+rw,go+r-w,a+X' -C "$tmp" -cf "$tmp/payload.tar" "$kind"
    gzip -n -c "$tmp/payload.tar" > "$pending/$archive"
done
(
    cd "$pending"
    sha256sum "$prefix-cli-$mode.tar.gz" "$prefix-gtk4-$mode.tar.gz" > SHA256SUMS
)
chmod 755 -- "$pending"
mv -nT -- "$pending" "$output"
[ ! -d "$pending" ] || die "output already exists: $output"
pending=
printf 'Created %s archives in %s from %s\n' "$mode" "$output" "$commit"
