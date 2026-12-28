package git

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// This fixture validates system Git's machine-readable output before we commit
// to an observation API. It never requires network access or a user Git config.
func TestObservationFixture(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := filepath.Join(root, "main repo")
	run := func(dir string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command("git", append([]string{"--no-optional-locks"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Fatalf("git %q: %v: %s", args, err, exit.Stderr)
			}
			t.Fatalf("git %q: %v", args, err)
		}
		return out
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	run(root, "init", "--initial-branch=main", repo)
	write("tracked.txt", "original\n")
	run(repo, "add", "--", "tracked.txt")
	run(repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"commit", "-m", "Initial")
	worktree := filepath.Join(root, "linked tree")
	run(repo, "worktree", "add", "--detach", worktree)
	write("tracked.txt", "modified\n")
	unusual := "résumé draft\nv2.txt"
	write(unusual, "untracked\n")

	assertRecord := func(out []byte, record string) {
		t.Helper()
		for _, field := range bytes.Split(out, []byte{0}) {
			if string(field) == record {
				return
			}
		}
		t.Fatalf("missing record %q in %q", record, out)
	}
	status := run(repo, "status", "--porcelain=v1", "-z", "--branch")
	assertRecord(status, "## main")
	assertRecord(status, " M tracked.txt")
	assertRecord(status, "?? "+unusual)
	assertRecord(run(worktree, "status", "--porcelain=v1", "-z", "--branch"), "## HEAD (no branch)")
	trees := run(repo, "worktree", "list", "--porcelain", "-z")
	assertRecord(trees, "worktree "+worktree)
	assertRecord(trees, "detached")
}
