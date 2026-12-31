// Package gitobserve reports local Git state and advisory changed-path hints.
package gitobserve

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

const (
	observationTimeout = 5 * time.Second
	outputLimit        = 4 << 20
)

// ErrOutputLimit means no complete observation could be returned within the output budget.
var ErrOutputLimit = errors.New("git observation output limit exceeded")

// Observation describes one status sample, not a verification result.
type Observation struct {
	Root, GitDir, CommonDir string
	Branch, HEAD            string // HEAD is empty on an unborn branch.
	Detached                bool
	Changes                 []Change
}

func (o Observation) Dirty() bool { return len(o.Changes) != 0 }

// Change preserves raw Git path bytes in strings. XY is the index/worktree
// status pair, or "??" for untracked paths.
type Change struct {
	XY, Path, OriginalPath string
}

// Observe uses system Git from the application's trusted PATH. registeredRoot
// must come from the caller's trusted worktree registry, not an arbitrary path
// supplied by an observation consumer. This is not a sandbox for hostile
// repositories, concurrent metadata replacement, or hostile filesystems.
func Observe(ctx context.Context, registeredRoot string) (Observation, error) {
	return observe(ctx, registeredRoot, "", "")
}

// ObserveRegistered checks a previously sampled worktree identity before running
// Git. It does not detect replacement at the exact same metadata paths.
func ObserveRegistered(ctx context.Context, root, gitDir, commonDir string) (Observation, error) {
	return observe(ctx, root, gitDir, commonDir)
}

func observe(ctx context.Context, registeredRoot, gitDir, commonDir string) (Observation, error) {
	ctx, cancel := context.WithTimeout(ctx, observationTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Observation{}, err
	}
	o, err := locate(registeredRoot)
	if err != nil {
		return Observation{}, err
	}
	if gitDir != "" && (o.Root != registeredRoot || o.GitDir != gitDir || o.CommonDir != commonDir) {
		return Observation{}, errors.New("registered Git worktree identity changed")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return Observation{}, err
	}
	if !filepath.IsAbs(git) {
		return Observation{}, errors.New("Git executable must resolve to an absolute path")
	}
	run := func(args ...string) (string, error) {
		return runGit(ctx, git, o, args...)
	}
	for _, file := range []string{filepath.Join(o.CommonDir, "config"), filepath.Join(o.GitDir, "config.worktree")} {
		if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
			continue
		}
		// Parse only this file, without entering the repository or following
		// includes. Check the per-worktree file even if it appears inactive.
		config, err := runGit(ctx, git, Observation{Root: o.Root, GitDir: os.DevNull},
			"config", "--file", file, "--null", "--no-includes", "--list")
		if err != nil {
			return Observation{}, err
		}
		if err := checkConfig(config); err != nil {
			return Observation{}, err
		}
	}
	raw, err := run("status", "--porcelain=v2", "-z", "--branch", "--no-ahead-behind",
		"--no-show-stash", "--untracked-files=all", "--ignore-submodules=all", "--renames")
	if err != nil {
		return Observation{}, err
	}
	if err := parseStatus(raw, &o); err != nil {
		return Observation{}, err
	}
	// Status's "all" avoids looking into submodule checkouts, but also hides
	// staged gitlink updates. Restore those from the parent index vs HEAD.
	cached, err := run("diff", "--cached", "--raw", "-z", "--no-renames",
		"--ignore-submodules=none", "--no-ext-diff", "--no-textconv", "--")
	if err != nil {
		return Observation{}, err
	}
	if err := addGitlinkChanges(cached, &o); err != nil {
		return Observation{}, err
	}
	// Porcelain uses a sentinel that can also be a literal branch name.
	if o.Branch == "(detached)" {
		ref, err := run("symbolic-ref", "--quiet", "HEAD")
		var exit *exec.ExitError
		switch {
		case err == nil && ref == "refs/heads/(detached)\n":
		case errors.As(err, &exit) && exit.ExitCode() == 1 && o.HEAD != "":
			o.Branch, o.Detached = "", true
		default:
			return Observation{}, fmt.Errorf("could not disambiguate HEAD: %v", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return Observation{}, err
	}
	return o, nil
}

func runGit(ctx context.Context, git string, o Observation, args ...string) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, git, append([]string{
		"--no-optional-locks", "--git-dir=" + o.GitDir, "--work-tree=" + o.Root,
		"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"-c", "core.attributesFile=" + os.DevNull,
	}, args...)...)
	cmd.Dir = o.Root
	cmd.Env = []string{"LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=" + os.DevNull,
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_ATTR_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_PROTOCOL_FROM_USER=0",
		"GIT_ALLOW_PROTOCOL="}
	if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" {
		cmd.Env = append(cmd.Env, "SystemRoot="+systemRoot)
	}
	stdout, stderr := cappedOutput{cancel: cancel}, cappedOutput{cancel: cancel}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 250 * time.Millisecond
	err := cmd.Run()
	if stdout.overflow || stderr.overflow {
		return "", ErrOutputLimit
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		// Don't surface repository-controlled diagnostics or config values.
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.buf.String(), nil
}

type cappedOutput struct {
	buf      bytes.Buffer
	cancel   context.CancelFunc
	overflow bool
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > outputLimit-b.buf.Len() {
		b.overflow = true
		b.cancel()
		return 0, ErrOutputLimit
	}
	return b.buf.Write(p)
}

func checkConfig(raw string) error {
	for raw != "" {
		entry, rest, ok := strings.Cut(raw, "\x00")
		if !ok || entry == "" {
			return errors.New("invalid Git config output")
		}
		raw = rest
		key, value, _ := strings.Cut(entry, "\n")
		switch key {
		case "core.repositoryformatversion":
			if value == "0" || value == "1" {
				continue
			}
		case "core.bare", "core.fsmonitor", "core.untrackedcache", "core.splitindex":
			if value == "false" {
				continue
			}
		case "core.filemode", "core.logallrefupdates", "core.ignorecase", "core.precomposeunicode",
			"core.symlinks", "core.autocrlf", "core.eol", "core.safecrlf", "core.protecthfs",
			"core.protectntfs", "core.attributesfile", "extensions.worktreeconfig",
			"user.name", "user.email", "init.defaultbranch":
			continue
		case "extensions.objectformat":
			if value == "sha1" || value == "sha256" {
				continue
			}
		default:
			if section, name, ok := subsectionKey(key); ok {
				if section == "remote" && (name == "url" || name == "pushurl" || name == "fetch") ||
					section == "branch" && (name == "remote" || name == "merge" || name == "pushremote" || name == "rebase") {
					continue
				}
			}
		}
		return fmt.Errorf("unsupported Git configuration key %q", key)
	}
	return nil
}

func subsectionKey(key string) (section, name string, ok bool) {
	section, rest, hasSection := strings.Cut(key, ".")
	i := strings.LastIndexByte(rest, '.')
	if hasSection && i > 0 {
		return section, rest[i+1:], true
	}
	return "", "", false
}

func locate(root string) (Observation, error) {
	if !filepath.IsAbs(root) {
		return Observation{}, errors.New("registered worktree root must be absolute")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return Observation{}, err
	}
	dotGit := filepath.Join(root, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return Observation{}, err
	}
	o := Observation{Root: root, GitDir: dotGit, CommonDir: dotGit}
	switch {
	case info.IsDir():
		if err := absent(filepath.Join(dotGit, "commondir")); err != nil {
			return Observation{}, err
		}
	case info.Mode().IsRegular():
		pointer, err := metadataLine(dotGit, "gitdir: ")
		if err != nil {
			return Observation{}, err
		}
		o.GitDir, err = resolve(root, pointer)
		if err != nil {
			return Observation{}, err
		}
		common, err := metadataLine(filepath.Join(o.GitDir, "commondir"), "")
		if err != nil {
			return Observation{}, err
		}
		o.CommonDir, err = resolve(o.GitDir, common)
		if err != nil {
			return Observation{}, err
		}
		backlink, err := metadataLine(filepath.Join(o.GitDir, "gitdir"), "")
		if err != nil {
			return Observation{}, err
		}
		back, err := resolve(o.GitDir, backlink)
		if err != nil || back != dotGit || filepath.Dir(o.GitDir) != filepath.Join(o.CommonDir, "worktrees") {
			return Observation{}, errors.New("unsupported or mismatched linked worktree")
		}
	default:
		return Observation{}, errors.New("unsupported .git entry")
	}
	for _, path := range []string{
		filepath.Join(o.CommonDir, "config"), filepath.Join(o.GitDir, "config.worktree"),
		filepath.Join(o.GitDir, "index"), filepath.Join(o.GitDir, "HEAD"),
	} {
		info, err := os.Lstat(path)
		if !errors.Is(err, os.ErrNotExist) && (err != nil || !info.Mode().IsRegular()) {
			return Observation{}, fmt.Errorf("unsupported Git metadata file %q", path)
		}
	}
	for _, path := range []string{
		filepath.Join(o.CommonDir, "objects", "info", "alternates"),
		filepath.Join(o.CommonDir, "objects", "info", "http-alternates"),
	} {
		if err := absent(path); err != nil {
			return Observation{}, err
		}
	}
	for _, dir := range []string{o.CommonDir, o.GitDir} {
		if err := rejectSplitIndex(dir); err != nil {
			return Observation{}, err
		}
		if o.CommonDir == o.GitDir {
			break
		}
	}
	return o, nil
}

func rejectSplitIndex(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	// Reading a split index can freshen shared-index mtimes even without locks.
	names, err := f.Readdirnames(4097)
	if err != nil && err != io.EOF {
		return err
	}
	if len(names) > 4096 {
		return errors.New("too many Git metadata entries")
	}
	for _, name := range names {
		if strings.HasPrefix(name, "sharedindex.") {
			return errors.New("split index is unsupported")
		}
	}
	return nil
}

func absent(path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("unsupported or inaccessible Git metadata %q", path)
	}
	return nil
}

func metadataLine(path, prefix string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected regular Git pointer file %q", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return "", err
	}
	s := strings.TrimRight(string(b), "\r\n")
	value, ok := strings.CutPrefix(s, prefix)
	if len(b) > 8192 || !ok || value == "" || strings.ContainsRune(value, 0) {
		return "", fmt.Errorf("invalid Git pointer file %q", path)
	}
	return value, nil
}

func resolve(base, path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return filepath.EvalSymlinks(path)
}
