#!/bin/sh
set -eu
[ "$#" -eq 1 ] && [ -x "$1" ] || { echo "Usage: $0 /path/to/docket" >&2; exit 2; }
cli=$1
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
repo="$tmp/repo"
linked="$tmp/linked tree"
git init -q --initial-branch=main "$repo"
commit() { git -C "$1" -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm "$2"; }
printf test > "$repo/file"
git -C "$repo" add file
commit "$repo" initial
git -C "$repo" worktree add -qb work "$linked"
run() { "$cli" --workspace "$tmp/workspace" --json "$@"; }
run init >/dev/null
project=$(run project create Test | jq -er .id)
task=$(run task create "$project" 'Read-only Git fixture' | jq -er .id)
req=$(run requirement add "$task" 'Observed changes remain distinct from evidence' | jq -er .id)
head=$(run git register "$project" "$linked" | jq -er 'select(.profile == "generic" and .branch == "work") | .head')
index=$(git -C "$linked" rev-parse --path-format=absolute --git-path index)
cp "$index" "$tmp/index.copy"
mtime=$(stat -c '%y' "$index")
printf '%s\n' '{"require":{"laravel/framework":"^12.0"}}' > "$linked/composer.json"
mkdir "$linked/routes"
name=$(printf 'routes/work café\nfile.php')
printf php > "$linked/$name"
run git observe "$task" | jq -e --arg name "$name" '
  .dirty and .profile == "laravel" and any(.changes[]; .path == $name)
' >/dev/null
cmp "$index" "$tmp/index.copy"
[ "$mtime" = "$(stat -c '%y' "$index")" ]
run evidence links "$task" | jq -e '. == []' >/dev/null
evidence=$(run evidence add "$task" Fixture unknown 'Fixture claim, not execution' | jq -er .id)
run evidence link "$task" "$evidence" "$req" "$head" | jq -e '.commit_status == "matches_last_observation"' >/dev/null
git -C "$linked" add composer.json
commit "$linked" second
git -C "$linked" switch -q --detach
run git observe "$task" | jq -e '.detached' >/dev/null
run evidence links "$task" | jq -e '.[0].commit_status == "stale"' >/dev/null
printf '%s\n' 'Git fixture acceptance passed; no real repository qualification claimed.'
