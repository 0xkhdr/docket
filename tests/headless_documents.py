"""Offline acceptance test against a built Docket binary."""

import json
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import subprocess
import sys
import tempfile


def check(binary, root):
    prefix = [binary, "--workspace", str(root / "workspace")]

    def call(*args, body=None, code=0):
        result = subprocess.run(
            prefix + list(args), input=body, capture_output=True, timeout=15
        )
        assert result.returncode == code, (args, result)
        if code:
            assert not result.stdout and result.stderr, result
            return None
        assert not result.stderr, result
        return json.loads(result.stdout)

    call("show", "unknown", code=3)
    call("backup", str(root / "missing-source-backup"), code=3)
    assert not (root / "workspace").exists()
    assert not (root / "missing-source-backup").exists()
    repo = root / "local repo"
    subprocess.run(["git", "init", "--initial-branch=main", str(repo)], check=True, capture_output=True, timeout=15)
    (repo / "café.txt").write_text("untracked", encoding="utf-8")
    git_project = call("project", "add", "--path", str(repo))
    observed = call("git", "status", git_project["id"])
    assert observed["branch"] == "main" and observed["dirty"]
    assert observed["profile"] == "generic"
    assert observed["changes"] == [{"xy": "??", "path": "café.txt", "categories": ["unknown"]}]
    (repo / "composer.json").write_text('{"require":{"laravel/framework":"^12.0"}}', encoding="utf-8")
    (repo / "routes").mkdir()
    (repo / "routes" / "web.php").write_text("<?php\n", encoding="utf-8")
    laravel = call("git", "status", git_project["id"])
    assert laravel["profile"] == "laravel"
    assert "routes" in next(item["categories"] for item in laravel["changes"] if item["path"] == "routes/web.php")
    linked = call("create", "--project", git_project["id"], "--title", "Link local branch")
    link = call("branch", "link", linked["id"])
    assert link["branch"] == "main"
    assert link["worktree"] == str(repo.resolve())
    assert call("branch", "show", linked["id"]) == link
    assert call("branch", "link", linked["id"]) == link
    assert call("resume", linked["id"])["git_link"] == link
    call("git", "status", "missing", code=3)
    project = call("project", "add", "--path", str(root))
    assert call("project", "list") == [project, git_project]
    assert call("list", "--project", project["id"]) == []
    docket = call("create", "--project", project["id"], "--title", "Offline note")
    assert call("list", "--project", project["id"]) == [docket]
    assert call("show", docket["id"]) == docket

    note = (docket["id"], "note")
    body = "# Investigation\n\nPreserve spaces and café.\n"
    first = call("document", "save", *note, "--expected", "0", body=body.encode())
    assert first == {
        "docket_id": docket["id"],
        "kind": "note",
        "revision": 1,
        "body": body,
    }
    assert call("document", "read", *note) == first
    assert call("search", "CAFÉ") == [
        {"docket_id": docket["id"], "title": docket["title"], "kind": "note"}
    ]
    assert call("search", "offline note") == [
        {"docket_id": docket["id"], "title": docket["title"]}
    ]
    call("document", "save", *note, "--expected", "0", body=b"stale edit\n", code=4)
    assert call("document", "read", *note) == first
    second = call("document", "save", *note, "--expected", "1", body=b"Revision two\n")
    assert second["revision"] == 2 and second["body"] == "Revision two\n"
    assert call("document", "read", *note) == second
    assert call("search", "CAFÉ") == []
    call("document", "read", docket["id"], "spec", code=3)
    call("document", "save", *note, "--expected", "2", body=b"\xff", code=2)
    call("document", "save", *note, "--expected", "2", body=b"x" * ((1 << 20) + 1), code=2)
    assert call("document", "read", *note) == second

    def write_contender(number):
        body = f"Contender {number}\n"
        result = subprocess.run(
            prefix + ["document", "save", *note, "--expected", "2"],
            input=body.encode(), capture_output=True, timeout=15,
        )
        return result, body

    with ThreadPoolExecutor(max_workers=2) as executor:
        contenders = list(executor.map(write_contender, range(2)))
    assert sorted(result.returncode for result, _ in contenders) == [0, 4], contenders
    winner, body = next(pair for pair in contenders if pair[0].returncode == 0)
    saved = json.loads(winner.stdout)
    assert saved["revision"] == 3 and saved["body"] == body
    assert call("document", "read", *note) == saved
    spec = "<script>literal export marker</script>"
    call("document", "save", docket["id"], "spec", "--expected", "0", body=spec.encode())
    export = subprocess.check_output(prefix + ["export", docket["id"]], text=True, timeout=15)
    assert "## Note" in export and body.strip() in export
    assert "## Specification" in export and f"    {spec}" in export
    assert "Preserve spaces and café." not in export
    assert call("document", "recoverable") == []
    documents = root / "workspace" / "documents"
    committed = next(documents.rglob("body.md"))
    interrupted = committed.parent / "staged.md"
    interrupted.write_text("Uncommitted bytes", encoding="utf-8")
    assert call("document", "recoverable") == [
        interrupted.relative_to(root / "workspace").as_posix()
    ]
    assert interrupted.read_text(encoding="utf-8") == "Uncommitted bytes"
    verification = call("verify")
    assert verification["revisions_checked"] == 4
    assert verification["recoverable_paths"] == call("document", "recoverable")
    assert not verification["recoverable_truncated"]
    staged = call("stage", docket["id"], "--stage", "implementing", "--expected",
                  str(docket["version"]), "--reason", "Ready to implement")
    archived = call("archive", docket["id"], "--expected", str(staged["version"]),
                    "--reason", "Work paused for later")
    assert archived["archived"] and archived["stage"] == "implementing"
    assert call("list", "--project", project["id"]) == []
    assert call("list", "--project", project["id"], "--archived") == [archived]
    assert call("search", "offline note") == []
    assert call("search", "offline note", "--archived")[0]["docket_id"] == docket["id"]
    assert call("document", "read", *note) == saved
    call("unarchive", docket["id"], "--expected", str(staged["version"]),
         "--reason", "Stale restore", code=4)
    restored = call("unarchive", docket["id"], "--expected", str(archived["version"]),
                    "--reason", "Work resumed")
    assert not restored["archived"] and restored["stage"] == "implementing"
    assert call("list", "--project", project["id"]) == [restored]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="docket-acceptance-") as directory:
        check(str(Path(sys.argv[1]).resolve(strict=True)), Path(directory))
