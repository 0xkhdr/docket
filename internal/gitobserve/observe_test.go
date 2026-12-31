package gitobserve

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (string, func(string, ...string)) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("system Git is not installed")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return base, func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
			"GIT_TEMPLATE_DIR="+filepath.Join(base, "unused-template"), "GIT_CONFIG_SYSTEM="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", args, err, out)
		}
	}
}

func write(t *testing.T, name, contents string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestObserveLinkedAndRename(t *testing.T) {
	base, git := fixture(t)
	root, linked := filepath.Join(base, "main tree"), filepath.Join(base, "linked tree")
	git(base, "init", "--initial-branch=(detached)", root)
	observe := func(path string) Observation {
		t.Helper()
		o, err := Observe(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if o := observe(root); o.Branch != "(detached)" || o.Detached || o.Dirty() || o.HEAD != "" {
		t.Fatalf("unborn: %+v", o)
	}
	old, newName := "old name", "new name"
	if runtime.GOOS != "windows" {
		old, newName = "old\nname", "new \tname\xff"
	}
	write(t, filepath.Join(root, old), "committed\n")
	git(root, "add", "--", old)
	git(root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "fixture")
	git(root, "worktree", "add", "--detach", linked)
	git(root, "mv", "--", old, newName)
	write(t, filepath.Join(root, newName), "modified after staging the rename\n")
	write(t, filepath.Join(root, "- untracked"), "new\n")
	stale := time.Unix(1234567890, 0)
	if err := os.Chtimes(filepath.Join(linked, old), stale, stale); err != nil {
		t.Fatal(err)
	}
	linkedIndex := filepath.Join(root, ".git", "worktrees", "linked-tree", "index")
	indexes := []string{filepath.Join(root, ".git", "index"), linkedIndex}
	type snapshot struct {
		bytes string
		mtime time.Time
	}
	capture := func() []snapshot {
		t.Helper()
		var snapshots []snapshot
		for _, index := range indexes {
			b, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(index)
			if err != nil {
				t.Fatal(err)
			}
			snapshots = append(snapshots, snapshot{string(b), info.ModTime()})
			if _, err := os.Lstat(index + ".lock"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected index lock: %v", err)
			}
		}
		return snapshots
	}
	before := capture()
	trace := filepath.Join(base, "trace")
	t.Setenv("GIT_DIR", filepath.Join(base, "missing"))
	t.Setenv("GIT_WORK_TREE", linked)
	t.Setenv("GIT_INDEX_FILE", linkedIndex)
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	t.Setenv("GIT_TRACE", trace)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", "unexpected")
	main := observe(root)
	want := []Change{{XY: "RM", Path: newName, OriginalPath: old}, {XY: "??", Path: "- untracked"}}
	if main.Root != root || main.Branch != "(detached)" || main.Detached || !main.Dirty() || !reflect.DeepEqual(main.Changes, want) {
		t.Fatalf("main: %+v, want %+v", main, want)
	}
	if o := observe(linked); o.Root != linked || o.CommonDir != main.GitDir || o.GitDir != filepath.Dir(linkedIndex) ||
		!o.Detached || o.Branch != "" || o.HEAD == "" || o.HEAD != main.HEAD || o.Dirty() {
		t.Fatalf("linked: %+v", o)
	}
	if !reflect.DeepEqual(capture(), before) {
		t.Fatal("observation altered an index")
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inherited tracing: %v", err)
	}
}

func TestObserveRejectsUnsupportedConfiguration(t *testing.T) {
	base, git := fixture(t)
	for _, key := range []string{"filter.example.clean", "diff.external", "core.hooksPath", "core.fsmonitor",
		"remote.origin.promisor", "alias.status", "include.path", "includeIf.gitdir:foo.path"} {
		t.Run(key, func(t *testing.T) {
			root := t.TempDir()
			git(root, "init", "--initial-branch=main")
			git(root, "config", key, filepath.Join(base, "does-not-exist"))
			if _, err := Observe(context.Background(), root); err == nil || !strings.Contains(err.Error(), "unsupported Git configuration") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	git(base, "init", "--initial-branch=main")
	child := filepath.Join(base, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(child, ".git"), "gitdir: ../.git\n")
	for _, root := range []string{"", child, filepath.Join(base, ".git")} {
		if _, err := Observe(context.Background(), root); err == nil {
			t.Errorf("accepted non-root %q", root)
		}
	}
	write(t, filepath.Join(base, ".git", "sharedindex.fixture"), "")
	if _, err := Observe(context.Background(), base); err == nil || !strings.Contains(err.Error(), "split index") {
		t.Fatalf("unexpected split index result: %v", err)
	}
}

func TestLinkedWorktreeConfigIsChecked(t *testing.T) {
	base, git := fixture(t)
	root, linked := filepath.Join(base, "main"), filepath.Join(base, "linked")
	git(base, "init", "--initial-branch=main", root)
	git(root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "fixture")
	git(root, "worktree", "add", "-b", "topic", linked)
	git(root, "config", "extensions.worktreeConfig", "true")
	git(linked, "config", "--worktree", "core.filemode", "false")
	if got, err := Observe(context.Background(), linked); err != nil || got.Branch != "topic" {
		t.Fatalf("linked branch: %+v, %v", got, err)
	}
	git(linked, "config", "--worktree", "filter.example.process", "unsupported")
	if _, err := Observe(context.Background(), linked); err == nil || !strings.Contains(err.Error(), "filter.example.process") {
		t.Fatalf("linked filter was not rejected: %v", err)
	}
	if _, err := Observe(context.Background(), root); err != nil {
		t.Fatalf("linked configuration affected main worktree: %v", err)
	}
}

func TestLinkedPointersWithEmbeddedNewlines(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("CR and LF are not valid Windows path bytes")
	}
	base, git := fixture(t)
	root, linked := filepath.Join(base, "main\r\ntree"), filepath.Join(base, "linked\n\rtree")
	git(base, "init", "--initial-branch=main", root)
	git(root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "fixture")
	git(root, "worktree", "add", "--detach", linked)
	o, err := Observe(context.Background(), linked)
	if err != nil || o.Root != linked || o.CommonDir != filepath.Join(root, ".git") || !o.Detached {
		t.Fatalf("linked paths: %+v, %v", o, err)
	}
	backlink := filepath.Join(o.GitDir, "gitdir")
	for _, invalid := range []string{
		filepath.Join(root, ".git") + "\n",
		filepath.Join(linked, ".git") + "\x00\n",
		strings.Repeat("x", 8193),
	} {
		write(t, backlink, invalid)
		if _, err := Observe(context.Background(), linked); err == nil {
			t.Fatalf("accepted invalid backlink of %d bytes", len(invalid))
		}
	}
}

func TestObserveStagedGitlinksWithoutNestedStatus(t *testing.T) {
	base, git := fixture(t)
	git(base, "init", "--initial-branch=main")
	commit := func() {
		git(base, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "fixture")
	}
	nested := filepath.Join(base, "nested")
	git(base, "init", "--initial-branch=nested", nested)
	git(nested, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "nested")
	write(t, filepath.Join(nested, "dirty"), "do not report\n")
	git(base, "add", "--", "nested")
	check := func(want ...Change) {
		t.Helper()
		o, err := Observe(context.Background(), base)
		if err != nil || !reflect.DeepEqual(o.Changes, want) {
			t.Fatalf("got %+v, %v; want %+v", o.Changes, err, want)
		}
	}
	check(Change{XY: "A.", Path: "nested"})
	commit()
	git(nested, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "different HEAD")
	check()
	git(base, "add", "--", "nested")
	check(Change{XY: "M.", Path: "nested"})
	commit()
	git(base, "rm", "--cached", "--", "nested")
	check(Change{XY: "??", Path: "nested/"}, Change{XY: "D.", Path: "nested"})
}

func TestCanceledAndOutputLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Observe(ctx, "/unused"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want canceled", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	out := cappedOutput{cancel: cancel}
	if _, err := io.Copy(&out, bytes.NewReader(make([]byte, outputLimit))); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(&out, "x"); !errors.Is(err, ErrOutputLimit) || ctx.Err() == nil || out.buf.Len() != outputLimit {
		t.Fatalf("overflow = %v, context = %v, length = %d", err, ctx.Err(), out.buf.Len())
	}
}

func TestMalformedStatus(t *testing.T) {
	headers := "# branch.oid (initial)\x00# branch.head main\x00"
	for _, raw := range []string{"", headers + "? x", headers + "? \x00",
		headers + "2 R. N... 100644 100644 100644 a b R100 dest\x00"} {
		if err := parseStatus(raw, &Observation{}); !errors.Is(err, errStatus) {
			t.Errorf("accepted %q", raw)
		}
	}
}
