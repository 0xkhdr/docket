#!/bin/sh
# Check the working tree, not the committed packaging snapshot.
set -eu

cd "$(dirname "$0")/.."
export GOWORK=off GOFLAGS= GOTOOLCHAIN=local

command -v go >/dev/null 2>&1 || { echo "check: Go is required" >&2; exit 1; }
for input in go.mod cmd/docket cmd/docket-gtk; do
    [ -e "$input" ] || { echo "check: missing $input; integrate the product first" >&2; exit 1; }
done
command -v cc >/dev/null 2>&1 &&
    command -v pkg-config >/dev/null 2>&1 &&
    pkg-config --exists gtk4 ||
    { echo "check: a C compiler, pkg-config and GTK4 development files are required" >&2; exit 1; }

# Exercise GTK/cgo code with the race detector, then verify that the headless
# command and its dependency graph work without cgo.
export CC=cc CGO_ENABLED=1
go test -mod=readonly -tags gtk -race ./...
go vet -mod=readonly -tags gtk ./...
CGO_ENABLED=0 go test -mod=readonly ./cmd/docket/...
