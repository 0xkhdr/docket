#!/bin/sh
# Synthetic smoke by default. A real-task run requires operator input.
set -eu

usage() {
    echo "Usage: $0 /path/to/built/docket [--real TITLE REQUIREMENT PLAN NOTE.md SPEC.md]" >&2
    exit 2
}

[ "$#" -ge 1 ] || usage
cli=$1
shift
[ -x "$cli" ] || usage
mode=synthetic
if [ "$#" -eq 6 ] && [ "$1" = --real ]; then
    mode=real
    title=$2 requirement=$3 plan=$4 note=$5 spec=$6
elif [ "$#" -ne 0 ]; then
    usage
fi
command -v jq >/dev/null

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
trap 'exit 1' HUP INT TERM
if [ "$mode" = synthetic ]; then
    title='Synthetic workspace walkthrough'
    requirement='Confirm the synthetic artifact locally'
    plan='Inspect the synthetic artifact'
    note="$scratch/note.md"
    spec="$scratch/spec.md"
    printf '%s\n' '# Synthetic note' >"$note"
    printf '%s\n' '# Synthetic specification' >"$spec"
fi

run() { "$cli" --workspace "$scratch/workspace" --json "$@"; }
restored() { "$cli" --workspace "$scratch/restored" --json "$@"; }

# Exercise the default independently of the explicit workspace.
export XDG_DATA_HOME="$scratch/xdg"
"$cli" --json init | jq -e --arg path "$XDG_DATA_HOME/docket" '.path == $path' >/dev/null
run init >/dev/null
project=$(run project create 'Manual offline work' | jq -er .id)
run project list | jq -e --arg id "$project" 'map(.id) == [$id]' >/dev/null
run project show "$project" | jq -e --arg id "$project" '.id == $id' >/dev/null
task=$(run task create "$project" "$title" | jq -er '.id | strings')
run task list "$project" | jq -e --arg id "$task" 'map(.id) == [$id]' >/dev/null
run task show "$task" | jq -e '.state == "active"' >/dev/null

run note save --expected 0 "$task" "$note" | jq -e '.revision == 1' >/dev/null
run spec save --expected 0 "$task" "$spec" | jq -e '.revision == 1' >/dev/null
marker="offline-resume-$task"
{
    cat "$note"
    printf '\n\n%s\n' "$marker"
} >"$scratch/note-current.md"
run note save --expected 1 "$task" - <"$scratch/note-current.md" | jq -e '.revision == 2' >/dev/null
rc=0
run note save --expected 1 "$task" "$note" >"$scratch/conflict.json" 2>"$scratch/conflict.stderr" || rc=$?
[ "$rc" -eq 3 ]
[ ! -s "$scratch/conflict.stderr" ]
jq -e '.error | .code == "conflict" and .expected == 1 and .current == 2' "$scratch/conflict.json" >/dev/null
run note show "$task" | jq -e --rawfile body "$scratch/note-current.md" '.revision == 2 and .body == $body' >/dev/null
run note show "$task" 1 | jq -e --rawfile body "$note" '.revision == 1 and .body == $body' >/dev/null
run spec show "$task" | jq -e --rawfile body "$spec" '.revision == 1 and .body == $body' >/dev/null
run search "$marker" | jq -e --arg id "$task" 'length == 1 and .[0].id == $id and .[0].matches == ["note"]' >/dev/null

req=$(run requirement add "$task" "$requirement" | jq -er .id)
item=$(run plan add "$task" "$plan" | jq -er .id)
run resume "$task" | jq -e --arg id "$task" --arg req "$req" --arg item "$item" '
    .task.id == $id and (.documents | length == 2) and
    (.requirements | map(.id) == [$req]) and
    (.plan | map(select(.done == false) | .id) == [$item]) and .manual_evidence == []
' >/dev/null

if [ "$mode" = real ]; then
    printf 'Task %s: carry out this real local activity now: %s\n' "$title" "$plan" >&2
    printf 'When the plan step is done, enter the human evidence source: ' >&2
    IFS= read -r source
    printf 'Observed outcome (passed, failed, not-run, unknown): ' >&2
    IFS= read -r outcome
    printf 'Describe what you actually observed: ' >&2
    IFS= read -r observation
    printf 'Local reference (optional): ' >&2
    IFS= read -r reference
else
    source='Synthetic operator'
    outcome=passed
    observation='Fixture claim, not a real verification result'
    reference='fixture only'
fi

run plan done "$task" "$item" | jq -e '.done' >/dev/null
run resume "$task" | jq -e '(.plan | all(.done)) and .manual_evidence == []' >/dev/null
evidence=$(run evidence add "$task" "$source" "$outcome" "$observation" "$reference" | jq -er .id)
run resume "$task" | jq -e --arg source "$source" --arg outcome "$outcome" --arg id "$evidence" '
    .manual_evidence | length == 1 and (.[0] | .source == $source and .outcome == $outcome and .id == $id)
' >/dev/null
"$cli" --workspace "$scratch/workspace" draft "$task" >"$scratch/unselected.md"
grep -Fq 'Unknown — no attributed evidence selected.' "$scratch/unselected.md"
"$cli" --workspace "$scratch/workspace" draft "$task" "$evidence" >"$scratch/draft.md"
grep -Fq 'Source: "Manual: ' "$scratch/draft.md"
if [ "$mode" = synthetic ]; then
    grep -Fq 'Source: "Manual: Synthetic operator"' "$scratch/draft.md"
fi
case "$outcome" in
    passed) expected='Reported pass (unverified)' ;;
    failed) expected='Reported failure (unverified)' ;;
    not-run) expected='Not run' ;;
    unknown) expected=Unknown ;;
esac
grep -Fq "Outcome: $expected" "$scratch/draft.md"
if [ "$mode" = real ]; then
    cat "$scratch/draft.md"
    printf 'Does the local draft accurately reflect the manual evidence? Type yes to continue: ' >&2
    IFS= read -r approved
    [ "$approved" = yes ]
fi

run complete "$task" | jq -e '.state == "complete"' >/dev/null
run archive "$task" | jq -e '.state == "archived"' >/dev/null
run task list "$project" | jq -e 'length == 0' >/dev/null
run verify | jq -e '.recovery_count == 0' >/dev/null
run backup "$scratch/bundle" >/dev/null
restored restore "$scratch/bundle" >/dev/null
restored verify | jq -e '.recovery_count == 0' >/dev/null
run resume "$task" >"$scratch/original.json"
restored resume "$task" >"$scratch/restored.json"
cmp "$scratch/original.json" "$scratch/restored.json"
restored note show "$task" 1 | jq -e --rawfile body "$note" '.body == $body' >/dev/null
"$cli" --workspace "$scratch/restored" draft "$task" "$evidence" >"$scratch/restored.md"
cmp "$scratch/draft.md" "$scratch/restored.md"

printf '%s workflow passed. Network isolation is not asserted by this script.\n' "$mode"
