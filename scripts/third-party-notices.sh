#!/bin/sh
# Emit notices for the modules linked by either Linux amd64 artifact.
set -eu
cd "$(dirname "$0")/.."
export GOOS=linux GOARCH=amd64 GOWORK=off GOFLAGS= LC_ALL=C
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
format='{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}'
CGO_ENABLED=0 go list -mod=readonly -deps -f "$format" ./cmd/docket >"$tmp/cli"
CGO_ENABLED=1 go list -mod=readonly -tags gtk -deps -f "$format" ./cmd/docket-gtk >"$tmp/gtk"
sort -u "$tmp/cli" "$tmp/gtk" >"$tmp/modules"
printf '%s\n' 'Docket Linux amd64 binary notices' \
  'GTK4 and native system libraries are supplied by the operating system, not redistributed in these archives.' \
  'The Go runtime and standard library are included in the executables.' ''
goroot=$(go env GOROOT)
if [ -f "$goroot/LICENSE" ]; then
    cat "$goroot/LICENSE"
    if [ -f "$goroot/PATENTS" ]; then cat "$goroot/PATENTS"; fi
else
    goversion=$(go version | awk '{split($3,v,"."); print substr(v[1],3) "." v[2]}')
    cat "/usr/share/doc/golang-$goversion-go/copyright"
fi
while IFS='|' read -r module version dir; do
    [ -n "$module" ] || continue
    [ -f "$dir/LICENSE" ] || { echo "Missing license: $module $version" >&2; exit 1; }
    printf '\n===== %s %s =====\n' "$module" "$version"
    for file in "$dir"/LICENSE* "$dir"/NOTICE* "$dir"/COPYING* "$dir"/PATENTS*; do
        [ -f "$file" ] || continue
        printf '\n--- %s ---\n' "${file##*/}"
        cat "$file"
    done
done <"$tmp/modules"
