"""Exercise the local decision workflow, including an actual terminal approval."""

import json
import os
from pathlib import Path
import pty
import subprocess
import sys
import tempfile
from datetime import datetime, timedelta, timezone


def check(binary, root):
    prefix = [binary, "--workspace", str(root / "workspace")]

    def call(*args, code=0):
        result = subprocess.run(prefix + list(args), input=b"", capture_output=True, timeout=15)
        assert result.returncode == code, (args, result)
        if code:
            assert not result.stdout and result.stderr, result
            return None
        return json.loads(result.stdout)

    project = call("project", "add", "--path", str(root))
    docket = call("create", "--project", project["id"], "--title", "Review storage")
    docket_id = docket["id"]
    requirement = call("requirement", "add", docket_id, "--title", "Preserve notes", "--body", "Save text unchanged")
    finding = call("finding", "add", docket_id, "--title", "A local file", "--body", "Markdown is portable")
    question = call("question", "add", docket_id, "--title", "What happens on conflict?")
    step = call("plan", "add", docket_id, "--title", "Write a test", "--body", "Run it offline")
    assert call("finding", "list", docket_id) == [finding]
    assert call("plan", "list", docket_id) == [step]
    assert call("resume", docket_id)["next_action"] == {
        "kind": "answer_question", "record_id": question["id"]
    }
    answer = call("question", "answer", docket_id, question["id"], "--expected", "1",
                  "--text", "Keep the saved version")
    assert answer["status"] == "answered"
    call("question", "answer", docket_id, question["id"], "--expected", "1", "--text", "Stale", code=4)
    call("plan", "status", docket_id, step["id"], "--expected", "1", "--status", "in_progress")
    call("plan", "status", docket_id, step["id"], "--expected", "2", "--status", "done")
    assert call("requirement", "list", docket_id) == [requirement]
    other = call("create", "--project", project["id"], "--title", "Separate activity")
    assert [event["action"] for event in call("activity", other["id"])] == ["docket.create"]
    proposal = call("decision", "propose", docket["id"], "--text", "Choose A", "--rationale", "Initial option")
    did = proposal["id"]
    assert call("decision", "list", docket["id"]) == [proposal]
    revised = call("decision", "revise", did, "--expected", "1", "--text", "Choose B", "--rationale", "Reviewed alternative")
    assert revised["version"] == 2
    call("decision", "accept", did, "--expected", "2", code=2)
    assert call("decision", "show", did) == revised

    master, terminal = pty.openpty()
    try:
        with subprocess.Popen(
            prefix + ["decision", "accept", did, "--expected", "2"],
            stdin=terminal, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        ) as proc:
            os.write(master, f"accept {did} {revised['revision']}\n".encode())
            stdout, stderr = proc.communicate(timeout=15)
            assert proc.returncode == 0, (stdout, stderr)
        accepted = json.loads(stdout)
    finally:
        os.close(terminal)
        os.close(master)
    assert accepted["accepted_revision"] == revised["revision"]
    assert accepted["accepted_by"] == "local-human:cli"
    call("decision", "revise", did, "--expected", str(accepted["version"]), "--text", "Overwrite", "--rationale", "Not allowed", code=4)
    assert call("decision", "show", did) == accepted
    assert call("resume", docket_id)["accepted_decisions"] == [accepted]
    draft = call("mr", "draft", docket_id)["markdown"]
    assert "Choose B" in draft and "Preserve notes" in draft
    assert "unknown" in draft.lower()
    assert draft == call("mr", "draft", docket_id)["markdown"]
    markdown = subprocess.check_output(
        prefix + ["mr", "draft", docket_id, "--markdown"], text=True, timeout=15
    )
    assert markdown.rstrip("\n") == draft.rstrip("\n")
    commit = "a" * 40
    evidence = call(
        "evidence", "add", docket_id, "--description", "Ran the offline check",
        "--outcome", "passed", "--commit", commit,
        "--requirement", requirement["id"], "--expected", "1",
    )
    assert call("evidence", "list", docket_id) == [evidence]
    current = call("mr", "draft", docket_id, "--commit", commit)["markdown"]
    assert "Ran the offline check" in current and "Current revision" in current
    stale = call("mr", "draft", docket_id, "--commit", "b" * 40)["markdown"]
    assert "Stale" in stale
    call("requirement", "status", docket_id, requirement["id"], "--expected", "1",
         "--status", "in_progress")
    stale_requirement = call("mr", "draft", docket_id, "--commit", commit)["markdown"]
    assert "Stale" in stale_requirement
    call("evidence", "add", other["id"], "--description", "Wrong Docket",
         "--outcome", "passed", "--commit", commit, "--requirement", requirement["id"],
         "--expected", "2", code=3)
    today = datetime.now(timezone.utc).date()
    standup = call("standup", docket_id, "--from", today.isoformat(),
                   "--to", (today + timedelta(days=1)).isoformat())["markdown"]
    assert "decision.accept" in standup and "do not establish that tests ran" in standup
    backup = str(root / "backup")
    restored = str(root / "restored")
    call("backup", backup)
    call("backup", backup, code=1)
    subprocess.run([binary, "--workspace", restored, "restore", backup], check=True,
                   capture_output=True, timeout=15)
    assert json.loads(subprocess.check_output(
        [binary, "--workspace", restored, "decision", "show", did], timeout=15
    )) == accepted
    assert json.loads(subprocess.check_output(
        [binary, "--workspace", restored, "evidence", "list", docket_id], timeout=15
    )) == [evidence]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="docket-decisions-") as directory:
        check(str(Path(sys.argv[1]).resolve(strict=True)), Path(directory))
