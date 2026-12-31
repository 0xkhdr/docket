#!/bin/sh
set -eu
[ "$#" -eq 1 ] && [ -x "$1" ] || { echo "Usage: $0 /path/to/docket" >&2; exit 2; }
cli=$1
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
run() { "$cli" --workspace "$tmp/workspace" --json "$@"; }
restored() { "$cli" --workspace "$tmp/restored" --json "$@"; }
run init >/dev/null
p=$(run project create Reports | jq -er .id)
t=$(run task create "$p" 'Fixture release notes' | jq -er .id)
run requirement add "$t" 'Keep unsupported claims explicit' >/dev/null
e=$(run evidence add "$t" Fixture not-run 'No independent check ran' | jq -er .id)
run draft "$t" | jq -er .markdown | grep -F 'no attributed evidence selected' >/dev/null
run report generate --expected 0 "$t" mrpr "$e" > "$tmp/draft"
run report generate --expected 1 "$t" mrpr "$e" > "$tmp/regenerated"
jq -en --slurpfile a "$tmp/draft" --slurpfile b "$tmp/regenerated" --arg evidence "$e" '
  $a[0].body == $b[0].body and ($a[0].body | contains("Outcome: Not run")) and
  ($b[0].provenance.inputs | any(.id == $evidence))
' >/dev/null
printf '# Edited local draft\n' | run report save --expected 2 "$t" mrpr - > "$tmp/edited"
jq -e '.revision == 3 and .provenance.generation_revision == 2' "$tmp/edited" >/dev/null
run report generate --expected 0 "$t" standup 2000-01-01T00:00:00Z 2100-01-01T00:00:00Z UTC |
    jq -e '.provenance.window.timezone == "UTC" and (.body | contains("No independent check ran"))' >/dev/null
run backup "$tmp/backup" >/dev/null
restored restore "$tmp/backup" >/dev/null
restored verify >/dev/null
restored report show "$t" mrpr > "$tmp/restored-draft"
cmp "$tmp/edited" "$tmp/restored-draft"
printf '%s\n' 'Local report fixture passed; no publication or live provider calls.'
