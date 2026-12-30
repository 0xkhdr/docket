"""Exercise registered Git worktrees and framework profiles through the CLI."""

import json
from pathlib import Path
import subprocess
import sys
import tempfile


def check(binary, root):
    repo, linked = root / "Laravel repo", root / "linked tree"
    prefix = [binary, "--workspace", str(root / "workspace")]

    def git(*args):
        return subprocess.check_output(
            ["git", "--no-optional-locks", "-C", str(repo), *args], timeout=15
        )

    def call(*args, code=0):
        result = subprocess.run(prefix + list(args), capture_output=True, timeout=15)
        assert result.returncode == code, (args, result)
        if code:
            assert not result.stdout and result.stderr
            return None
        return json.loads(result.stdout)

    repo.mkdir()
    git("init", "--initial-branch=main")
    (repo / "README.md").write_text("# Test repository\n", encoding="utf-8")
    git("add", "README.md")
    git("-c", "user.name=Docket Test", "-c", "user.email=docket@example.invalid",
        "commit", "-m", "Initial commit")
    git("worktree", "add", "-b", "feature/manual-task", str(linked))
    project = call("project", "add", "--path", str(linked))
    docket = call("create", "--project", project["id"], "--title", "Review route changes")
    assert call("git", "status", project["id"])["profile"] == "generic"
    link = call("branch", "link", docket["id"])
    assert link["branch"] == "feature/manual-task"

    (linked / "composer.json").write_text('{"require":{"laravel/framework":"^12.0"}}',
                                         encoding="utf-8")
    (linked / "routes").mkdir()
    (linked / "routes" / "révision\nroute.php").write_text("<?php\n", encoding="utf-8")
    gitdir = Path((linked / ".git").read_text().strip().removeprefix("gitdir: "))
    index = gitdir / "index"
    before = index.read_bytes(), index.stat().st_mtime_ns
    observed = call("git", "status", project["id"])
    assert observed["profile"] == "laravel" and observed["dirty"]
    assert "routes" in next(c["categories"] for c in observed["changes"]
                            if c["path"] == "routes/révision\nroute.php")
    assert call("resume", docket["id"])["git_link"] == link
    assert before == (index.read_bytes(), index.stat().st_mtime_ns)

    # Record a check against a commit that actually contains the classified
    # files, rather than attaching a dirty-tree result to the previous HEAD.
    git("-C", str(linked), "add", "composer.json", "routes")
    git("-C", str(linked), "-c", "user.name=Docket Test",
        "-c", "user.email=docket@example.invalid", "commit", "-m", "Add route fixture")
    revision = git("-C", str(linked), "rev-parse", "HEAD").decode().strip()
    assert git("-C", str(linked), "show", f"{revision}:routes/révision\nroute.php") == b"<?php\n"
    assert not call("git", "status", project["id"])["dirty"]
    call("evidence", "add", docket["id"], "--description", "Checked committed route fixture content",
         "--outcome", "passed", "--commit", revision)
    draft = call("mr", "draft", docket["id"], "--commit", revision)["markdown"]
    assert "Current revision" in draft and "Reported pass" in draft and revision in draft
    previous = git("-C", str(linked), "rev-parse", "HEAD^").decode().strip()
    assert "Stale" in call("mr", "draft", docket["id"], "--commit", previous)["markdown"]

    # Detach only the disposable fixture; Docket must not change the saved link.
    git("-C", str(linked), "switch", "--detach")
    (linked / "scratch.txt").write_text("dirty detached fixture", encoding="utf-8")
    observed = call("git", "status", project["id"])
    assert observed["detached"] and observed["dirty"] and observed["branch"] == ""
    call("branch", "link", docket["id"], code=2)
    assert call("resume", docket["id"])["git_link"] == link


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="docket-git-") as directory:
        check(str(Path(sys.argv[1]).resolve(strict=True)), Path(directory))
