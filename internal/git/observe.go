package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Observation is a local worktree snapshot. Branch is empty when Detached.
// An unborn branch has its name and is not detached.
type Observation struct {
	Root     string   `json:"root"`
	Branch   string   `json:"branch"`
	Detached bool     `json:"detached"`
	Dirty    bool     `json:"dirty"`
	Changes  []Change `json:"changes"`
}

// Change describes one staged, unstaged, or untracked status entry. XY is
// Git's porcelain v2 status (including "??"). OriginalPath is set for renames
// and copies. Paths are worktree-relative and may contain non-UTF-8 bytes.
type Change struct {
	XY           string `json:"xy"`
	Path         string `json:"path"`
	OriginalPath string `json:"original_path,omitempty"`
}

const (
	observationTimeout = 5 * time.Second
	maxGitOutput       = 4 << 20
	maxPointerSize     = 16 << 10
)

var errOutputLimit = errors.New("Git observation output exceeds 4 MiB")

// Observe inspects an already authorized repository root using system Git.
// It does not discover ancestor repositories or register/authorize a path.
// Standard linked worktrees are supported; separate Git dirs are not.
// The executable on PATH and the repository's on-disk metadata must be trusted
// and stable during observation. This is not a sandbox for hostile repositories.
// Submodule internals and ignored files are excluded.
func Observe(ctx context.Context, root string) (Observation, error) {
	ctx, cancel := context.WithTimeout(ctx, observationTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Observation{}, err
	}
	if root == "" {
		return Observation{}, errors.New("repository root is empty")
	}
	root, err := canonical(root)
	if err != nil {
		return Observation{}, fmt.Errorf("resolve repository root: %w", err)
	}
	gitDir, err := metadataDir(root)
	if err != nil {
		return Observation{}, fmt.Errorf("resolve repository metadata: %w", err)
	}
	executable, err := exec.LookPath("git")
	if err != nil {
		return Observation{}, fmt.Errorf("find system Git: %w", err)
	}
	// Audit the effective repository config without following config includes.
	// Reject executable filters instead of silently changing status semantics.
	config, err := runGit(ctx, executable, root, gitDir, "config", "--no-includes", "--null", "--name-only", "--list")
	if err != nil {
		return Observation{}, err
	}
	for key := range strings.SplitSeq(string(config), "\x00") {
		switch {
		case key == "include.path",
			strings.HasPrefix(key, "includeif.") && strings.HasSuffix(key, ".path"),
			strings.HasPrefix(key, "filter.") && (strings.HasSuffix(key, ".clean") || strings.HasSuffix(key, ".process")),
			key == "extensions.partialclone",
			strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".promisor"):
			return Observation{}, errors.New("repository configuration is unsupported for read-only observation (includes, external filters or partial clone)")
		}
	}
	out, err := runGit(ctx, executable, root, gitDir, "status", "--porcelain=v2", "-z", "--branch",
		"--no-ahead-behind", "--untracked-files=all", "--ignore-submodules=dirty", "--renames")
	if err != nil {
		return Observation{}, err
	}
	result, err := parseStatus(root, string(out))
	if err != nil || !result.Detached {
		return result, err
	}
	// Porcelain uses "(detached)" as a sentinel, but it is also a legal
	// branch name. Ask for the full symbolic ref only in that ambiguous case.
	ref, err := runGit(ctx, executable, root, gitDir, "symbolic-ref", "--quiet", "HEAD")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return result, nil
	}
	if err != nil {
		return Observation{}, err
	}
	branch, ok := strings.CutPrefix(strings.TrimSuffix(string(ref), "\n"), "refs/heads/")
	if !ok || branch == "" {
		return Observation{}, errors.New("HEAD does not point to a local branch")
	}
	result.Detached, result.Branch = false, branch
	return result, nil
}

func canonical(path string) (string, error) {
	if !filepath.IsAbs(path) {
		base, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return resolvePointer(base, path)
	}
	return filepath.EvalSymlinks(path)
}

func metadataDir(root string) (string, error) {
	dotGit := filepath.Join(root, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		// A commondir would redirect even with an explicit --git-dir.
		if _, err := os.Lstat(filepath.Join(dotGit, "commondir")); !os.IsNotExist(err) {
			return "", errors.New("unexpected commondir in main worktree")
		}
		return dotGit, nil
	}
	pointer, err := readPointer(dotGit)
	if err != nil {
		return "", err
	}
	target, ok := strings.CutPrefix(pointer, "gitdir: ")
	if !ok || target == "" {
		return "", errors.New("invalid .git pointer")
	}
	dir, err := resolvePointer(root, target)
	if err != nil {
		return "", err
	}
	// A linked worktree points to <common>/.git/worktrees/<id>, with
	// reciprocal pointers to its common metadata and its own .git file.
	parent := filepath.Dir(dir)
	common := filepath.Dir(parent)
	if filepath.Base(parent) != "worktrees" || filepath.Base(common) != ".git" {
		return "", errors.New("unsupported separate Git directory")
	}
	for name, want := range map[string]string{"gitdir": dotGit, "commondir": common} {
		value, err := readPointer(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		resolved, err := resolvePointer(dir, value)
		if err != nil {
			return "", err
		}
		if resolved != want {
			return "", errors.New("invalid linked worktree metadata")
		}
	}
	return dir, nil
}

func resolvePointer(base, path string) (string, error) {
	if !filepath.IsAbs(path) {
		// Do not clean a ".." before resolving a preceding symlink.
		path = base + string(filepath.Separator) + path
	}
	return filepath.EvalSymlinks(path)
}

func readPointer(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Git metadata pointer is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPointerSize+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxPointerSize {
		return "", errors.New("Git metadata pointer is too large")
	}
	value := strings.TrimRight(string(data), "\r\n")
	if value == "" || strings.ContainsRune(value, 0) {
		return "", errors.New("invalid Git metadata pointer")
	}
	return value, nil
}

func runGit(ctx context.Context, executable, root, gitDir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, append([]string{
		"--no-optional-locks", "--git-dir=" + gitDir, "--work-tree=" + root,
		"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"-c", "core.attributesFile=" + os.DevNull,
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "status.renames=true", "-c", "status.renameLimit=200",
	}, args...)...)
	cmd.Dir = root
	// Build the environment from scratch: no Git redirects, config injection,
	// tracing files, credential helpers, or inherited home configuration.
	cmd.Env = []string{
		"LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_ATTR_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1",
	}
	cmd.WaitDelay = 200 * time.Millisecond
	out := cappedOutput{cancel: cancel}
	cmd.Stdout = &out
	// Keep diagnostics out of errors: local paths or arbitrary config values
	// can be present in Git's stderr. A nil Stderr goes to the null device.
	err := cmd.Run()
	if out.exceeded {
		return nil, errOutputLimit
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.buf.Bytes(), nil
}

type cappedOutput struct {
	buf      bytes.Buffer
	cancel   context.CancelFunc
	exceeded bool
}

func (o *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > maxGitOutput-o.buf.Len() {
		o.exceeded = true
		o.cancel()
		return 0, errOutputLimit
	}
	return o.buf.Write(p)
}

func parseStatus(root, data string) (Observation, error) {
	result := Observation{Root: root}
	head := false
	invalid := errors.New("invalid Git porcelain v2 status")
	for data != "" {
		record, rest, ok := strings.Cut(data, "\x00")
		if !ok || len(record) < 2 || record[1] != ' ' {
			return Observation{}, invalid
		}
		data = rest
		change := Change{}
		var fields int
		switch record[0] {
		case '#':
			if branch, ok := strings.CutPrefix(record, "# branch.head "); ok {
				if head || branch == "" {
					return Observation{}, invalid
				}
				head = true
				result.Detached = branch == "(detached)"
				if !result.Detached {
					result.Branch = branch
				}
			}
			continue
		case '?':
			change.XY, change.Path = "??", record[2:]
		case '1':
			fields = 9
		case '2':
			fields = 10
			change.OriginalPath, data, ok = strings.Cut(data, "\x00")
			if !ok || change.OriginalPath == "" {
				return Observation{}, invalid
			}
		case 'u':
			fields = 11
		default:
			return Observation{}, invalid
		}
		if fields != 0 {
			parts := strings.SplitN(record, " ", fields)
			if len(parts) != fields || len(parts[1]) != 2 {
				return Observation{}, invalid
			}
			change.XY, change.Path = parts[1], parts[fields-1]
		}
		if change.Path == "" {
			return Observation{}, invalid
		}
		result.Changes = append(result.Changes, change)
	}
	if !head {
		return Observation{}, invalid
	}
	result.Dirty = len(result.Changes) != 0
	return result, nil
}
