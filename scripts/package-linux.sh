#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C TZ=UTC
unset CDPATH TAR_OPTIONS GZIP
umask 022

if [[ $# != 2 || ( $1 != headless && $1 != desktop && $1 != native-prototype ) || ! -d $2 ]]; then
    printf 'Usage: bash %s {headless|desktop|native-prototype} EXISTING_OUTPUT_PARENT\n' "$0" >&2
    exit 2
fi
[[ $(uname -s) == Linux ]] || { echo 'Run this on Linux.' >&2; exit 1; }

variant=$1
output_parent=$(cd -- "$2" && pwd -P)
temp_parent=$(cd -- "${TMPDIR:-/tmp}" && pwd -P)
repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
commit=$(git -C "$repo" rev-parse --verify 'HEAD^{commit}')
epoch=$(git -C "$repo" show -s --format=%ct "$commit")

# Do not inherit GOFLAGS, a developer's go.work, compiler flags, or an
# automatic toolchain upgrade. Use the native Go target and default caches.
build_env=(env -i "PATH=$PATH" "HOME=$HOME" "TMPDIR=$temp_parent"
    LC_ALL=C TZ=UTC GOENV=off GOWORK=off GOTOOLCHAIN=local "SOURCE_DATE_EPOCH=$epoch")
go_version=$("${build_env[@]}" go env GOVERSION)
arch=$("${build_env[@]}" go env GOHOSTARCH)
base="docket-$variant-linux-$arch-$commit"

if [[ $variant != headless ]]; then
    "${build_env[@]}" pkg-config --exists --print-errors gtk4
    gtk_version=$("${build_env[@]}" pkg-config --modversion gtk4)
    gcc_version=$("${build_env[@]}" gcc -dumpfullversion)
fi
if [[ $variant == desktop ]]; then
    webkit_version=$("${build_env[@]}" pkg-config --modversion webkitgtk-6.0)
fi

# Both directories are exclusive to this invocation. Keep them rather than
# deleting paths automatically, including after a failed build.
stage=$(mktemp -d -- "$temp_parent/docket-build.XXXXXXXX")
printf 'Build staging: %s\n' "$stage" >&2
mkdir -- "$stage/source" "$stage/$base"
git -C "$repo" archive --format=tar "$commit" | tar -xf - -C "$stage/source"

package="$stage/$base"
build_flags=(-mod=readonly -trimpath -buildvcs=false)
if [[ $variant == headless ]]; then
    binary=docket
    (cd -- "$stage/source" &&
        "${build_env[@]}" GOOS=linux "GOARCH=$arch" CGO_ENABLED=0 \
            go build "${build_flags[@]}" -o "$package/$binary" ./cmd/docket)
elif [[ $variant == desktop ]]; then
    binary=docket-desktop
    (cd -- "$stage/source/cmd/docket-desktop" &&
        "${build_env[@]}" GOOS=linux "GOARCH=$arch" CGO_ENABLED=1 CC=gcc \
            go build "${build_flags[@]}" -tags production -o "$package/$binary" .)
else
    binary=docket-gtk
    (cd -- "$stage/source" &&
        "${build_env[@]}" GOOS=linux "GOARCH=$arch" CGO_ENABLED=1 CC=gcc \
            go build "${build_flags[@]}" -tags gtk4 -o "$package/$binary" ./cmd/docket-gtk)
fi

{
    printf 'source_commit=%s\nsource_epoch=%s\n' "$commit" "$epoch"
    printf 'variant=%s\ntarget=linux/%s\ngo=%s\n' "$variant" "$arch" "$go_version"
    if [[ $variant != headless ]]; then
        printf 'gcc=%s\ngtk4=%s\n' "$gcc_version" "$gtk_version"
    fi
    if [[ $variant == desktop ]]; then
        printf 'webkitgtk-6.0=%s\n' "$webkit_version"
    fi
} > "$package/BUILD-INFO.txt"
chmod 0755 "$package" "$package/$binary"
chmod 0644 "$package/BUILD-INFO.txt"

# Construct and checksum the archive before creating the deliverable folder.
archive="$base.tar.gz"
(
    cd -- "$stage"
    tar --format=ustar --sort=name --mtime="@$epoch" \
        --owner=0 --group=0 --numeric-owner -cf - -- "$base" |
        gzip -n > "$archive"
    sha256sum -- "$archive" > "$archive.sha256"
)
output=$(mktemp -d -- "$output_parent/$base.XXXXXXXX")
cp -- "$stage/$archive" "$stage/$archive.sha256" "$output/"
printf '%s\n' "$output"
