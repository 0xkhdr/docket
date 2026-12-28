package git

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestObserveWorktrees(t *testing.T) {
	base, run := observationFixture(t)
	root, other := filepath.Join(base, "main repo"), filepath.Join(base, "other")
	run(base, "init", "--initial-branch=main", root)
	run(base, "init", "--initial-branch=other", other)
	observe := func(path string) Observation {
		t.Helper()
		got, err := Observe(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := observe(root); got.Branch != "main" || got.Detached || got.Dirty {
		t.Fatalf("unborn: %+v", got)
	}

	original := "old name"
	renamed := "new name"
	untracked := "untracked name"
	if runtime.GOOS != "windows" {
		original += "\nwith newline"
		renamed += "\twith tab"
		untracked += "\nwith newline"
	}
	writeFixture(t, filepath.Join(root, original), "initial contents\n")
	run(root, "add", "--", original)
	run(root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "Initial fixture")
	linked := filepath.Join(base, "linked tree")
	run(root, "worktree", "add", "--detach", linked)
	// A clean file with stale stat data gives status a reason to refresh the
	// linked index if optional writes are accidentally enabled.
	stale := time.Unix(1234567890, 0)
	if err := os.Chtimes(filepath.Join(linked, original), stale, stale); err != nil {
		t.Fatal(err)
	}
	run(root, "mv", "--", original, renamed)
	writeFixture(t, filepath.Join(root, untracked), "untracked\n")

	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_COMMON_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "include.path")
	t.Setenv("GIT_CONFIG_VALUE_0", filepath.Join(base, "not-config"))
	trace := filepath.Join(base, "git-trace")
	t.Setenv("GIT_TRACE", trace)
	before := snapshot(t, base)
	got := observe(root)
	want := []Change{{XY: "R.", Path: renamed, OriginalPath: original}, {XY: "??", Path: untracked}}
	if got.Root != root || got.Branch != "main" || !got.Dirty || got.Detached || !reflect.DeepEqual(got.Changes, want) {
		t.Fatalf("main: %+v; want changes %+v", got, want)
	}
	if got := observe(linked); got.Root != linked || got.Branch != "" || !got.Detached || got.Dirty {
		t.Fatalf("linked: %+v", got)
	}
	if after := snapshot(t, base); !reflect.DeepEqual(before, after) {
		t.Fatal("observation changed fixture contents or modification times")
	}
}

func TestObserveDetachedSentinelAsBranch(t *testing.T) {
	base, run := observationFixture(t)
	run(base, "init", "--initial-branch=(detached)")
	got, err := Observe(context.Background(), base)
	if err != nil || got.Detached || got.Branch != "(detached)" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestObserveRootBoundary(t *testing.T) {
	base, run := observationFixture(t)
	root := filepath.Join(base, "repo")
	run(base, "init", "--initial-branch=main", root)
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(child, ".git"), "gitdir: ../.git\n")
	plain := filepath.Join(root, "plain")
	if err := os.Mkdir(plain, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", child, plain, filepath.Join(root, ".git")} {
		if _, err := Observe(context.Background(), path); err == nil {
			t.Errorf("accepted non-root %q", path)
		}
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(root, alias); err == nil {
		got, err := Observe(context.Background(), alias)
		if err != nil || got.Root != root {
			t.Fatalf("canonical alias: %+v, %v", got, err)
		}
	}
	run(root, "config", "filter.example.clean", "unused-test-filter")
	if _, err := Observe(context.Background(), root); err == nil {
		t.Fatal("accepted executable filter configuration")
	}
}

func TestObserveCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Observe(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func TestCappedOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := cappedOutput{cancel: cancel}
	if n, err := out.Write(bytes.Repeat([]byte{'x'}, maxGitOutput)); n != maxGitOutput || err != nil {
		t.Fatalf("at limit: %d, %v", n, err)
	}
	if _, err := out.Write([]byte{'x'}); !errors.Is(err, errOutputLimit) || ctx.Err() == nil || out.buf.Len() != maxGitOutput {
		t.Fatalf("overflow: %v, context %v, buffered %d", err, ctx.Err(), out.buf.Len())
	}
}

func TestParseStatusRawPaths(t *testing.T) {
	got, err := parseStatus("/repo", "# branch.head main\x00? x\xff\n\t \x00")
	if err != nil || len(got.Changes) != 1 || got.Changes[0].Path != "x\xff\n\t " {
		t.Fatalf("raw path: %+v, %v", got, err)
	}
	for _, status := range []string{"", "# branch.head main", "# branch.head main\x00? \x00",
		"# branch.head main\x002 R. N... 100644 100644 100644 a a R100 dst\x00"} {
		if _, err := parseStatus("/repo", status); err == nil {
			t.Errorf("accepted malformed status %q", status)
		}
	}
}

func observationFixture(t *testing.T) (string, func(string, ...string)) {
	t.Helper()
	base, err := canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return base, func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_ATTR_NOSYSTEM=1", "GIT_TEMPLATE_DIR=" + filepath.Join(base, "empty-template")}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", args, err, out)
		}
	}
}

func writeFixture(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

type snapshotEntry struct {
	mode    fs.FileMode
	mtime   int64
	content string
}

func snapshot(t *testing.T, root string) map[string]snapshotEntry {
	t.Helper()
	out := make(map[string]snapshotEntry)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entry := snapshotEntry{mode: info.Mode(), mtime: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry.content = string(data)
		}
		out[path] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
