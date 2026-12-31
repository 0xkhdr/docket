package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/0xkhdr/docket/internal/report"
	"github.com/0xkhdr/docket/internal/workspace"
)

const usage = `Usage: docket [--workspace PATH] [--json] COMMAND

  init
  project create NAME | project list | project show ID
  task create PROJECT NAME | task list [PROJECT] | task show ID
  note show OWNER [REVISION] | note save --expected N OWNER FILE
  spec show OWNER [REVISION] | spec save --expected N OWNER FILE
  search QUERY | resume TASK
  requirement add TASK DESCRIPTION
  plan add TASK DESCRIPTION | plan done TASK ITEM
  evidence add TASK SOURCE OUTCOME DESCRIPTION [REFERENCE]
  evidence link TASK EVIDENCE REQUIREMENT LAST_OBSERVED_HEAD | evidence links TASK
  git register OWNER WORKTREE | git observe OWNER | git show OWNER
  draft TASK [EVIDENCE_ID ...]
  complete TASK | archive TASK
  backup NEW_BUNDLE_PATH | restore BUNDLE_PATH | verify
  mcp serve --project PROJECT

FILE may be "-" for stdin. Use --expected 0 for a first save.
OUTCOME: passed, failed, not-run, or unknown. Evidence is a manual claim.
Draft renders to stdout only; pass evidence IDs to select claims explicitly.
Archived tasks are hidden from task list but remain searchable and readable.
Restore uses --workspace as a new destination. Default workspace:
$XDG_DATA_HOME/docket (fallback: $HOME/.local/share/docket).
`

type request struct {
	command string
	args    []string
	expect  int
}

type status struct {
	Path string `json:"path"`
}

type markdown string

type failure struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Expected *int   `json:"expected,omitempty"`
	Current  *int   `json:"current,omitempty"`
}

var errUsage = errors.New("usage")

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) int {
	globals := flag.NewFlagSet("docket", flag.ContinueOnError)
	globals.SetOutput(io.Discard)
	root := globals.String("workspace", "", "workspace directory")
	machine := globals.Bool("json", false, "machine-readable output")
	// Recognize --json even if another global option fails first. Only the
	// global option prefix is scanned; positional text is not interpreted.
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json", "-json", "--json=true", "-json=true":
			*machine = true
		case "--workspace", "-workspace":
			i++
		default:
			if !strings.HasPrefix(args[i], "-") || args[i] == "--" {
				i = len(args)
			}
		}
	}
	fail := func(err error) int {
		f := failure{Code: "io", Message: err.Error()}
		exit := 1
		var conflict *workspace.ConflictError
		switch {
		case errors.Is(err, errUsage):
			f.Code, exit = "usage", 2
		case errors.As(err, &conflict):
			f.Code, exit = "conflict", 3
			f.Expected, f.Current = &conflict.Expected, &conflict.Current
		case errors.Is(err, workspace.ErrNotFound), errors.Is(err, os.ErrNotExist):
			f.Code, exit = "not_found", 4
		case errors.Is(err, workspace.ErrInvalid):
			f.Code, exit = "invalid", 2
		case errors.Is(err, workspace.ErrState), errors.Is(err, os.ErrExist):
			f.Code = "invalid_state"
		case errors.Is(err, workspace.ErrIntegrity):
			f.Code = "integrity"
		case errors.Is(err, workspace.ErrFormat):
			f.Code = "format"
		case errors.Is(err, workspace.ErrBusy):
			f.Code = "busy"
		}
		if *machine {
			_ = json.NewEncoder(out).Encode(struct {
				Error failure `json:"error"`
			}{f})
		} else {
			fmt.Fprintln(stderr, "docket:", f.Message)
		}
		return exit
	}
	if err := globals.Parse(args); errors.Is(err, flag.ErrHelp) {
		return printHelp(out, *machine)
	} else if err != nil {
		return fail(fmt.Errorf("%w: %v", errUsage, err))
	}
	args = globals.Args()
	explicit := false
	globals.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "workspace" })
	if len(args) > 0 && args[0] == "mcp" {
		return runMCP(ctx, *root, explicit, *machine, args[1:], stderr)
	}
	if len(args) == 1 && args[0] == "help" {
		return printHelp(out, *machine)
	}
	req, err := parse(args)
	if err != nil {
		return fail(err)
	}
	if explicit && *root == "" {
		return fail(fmt.Errorf("%w: empty --workspace", errUsage))
	}
	if *root == "" {
		*root, err = defaultWorkspace()
		if err != nil {
			return fail(err)
		}
	}
	var result any
	if req.command == "restore" {
		err = workspace.Restore(ctx, req.args[0], *root)
		result = status{*root}
	} else {
		var store *workspace.Store
		if req.command == "init" {
			store, err = workspace.Open(ctx, *root)
		} else {
			store, err = workspace.OpenExisting(ctx, *root)
		}
		if err != nil {
			return fail(err)
		}
		defer store.Close()
		result, err = execute(ctx, store, *root, req, in)
	}
	if err != nil {
		return fail(err)
	}
	if err := printResult(out, *machine, result); err != nil {
		fmt.Fprintln(stderr, "docket:", err)
		return 1
	}
	return 0
}

func printHelp(out io.Writer, machine bool) int {
	if err := printResult(out, machine, markdown(usage)); err != nil {
		return 1
	}
	return 0
}

func defaultWorkspace() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "docket"), nil
}

func printResult(out io.Writer, machine bool, result any) error {
	if !machine {
		switch value := result.(type) {
		case markdown:
			_, err := io.WriteString(out, string(value))
			return err
		case workspace.Document:
			_, err := io.WriteString(out, value.Body)
			return err
		}
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	if !machine {
		enc.SetIndent("", "  ")
	}
	if body, ok := result.(markdown); ok {
		return enc.Encode(struct {
			Markdown string `json:"markdown"`
		}{string(body)})
	}
	return enc.Encode(result)
}

type bounds struct{ min, max int }

var commands = map[string]bounds{
	"init": {0, 0}, "project create": {1, 1}, "project list": {0, 0}, "project show": {1, 1},
	"task create": {2, 2}, "task list": {0, 1}, "task show": {1, 1},
	"note show": {1, 2}, "note save": {2, 2}, "spec show": {1, 2}, "spec save": {2, 2},
	"search": {1, 1}, "resume": {1, 1}, "requirement add": {2, 2},
	"plan add": {2, 2}, "plan done": {2, 2}, "evidence add": {4, 5}, "draft": {1, -1},
	"evidence link": {4, 4}, "evidence links": {1, 1},
	"git register": {2, 2}, "git observe": {1, 1}, "git show": {1, 1},
	"complete": {1, 1}, "archive": {1, 1}, "backup": {1, 1}, "restore": {1, 1}, "verify": {0, 0},
}

func parse(args []string) (request, error) {
	var req request
	if len(args) == 0 {
		return req, fmt.Errorf("%w: specify a command; see docket help", errUsage)
	}
	req.command, req.args = args[0], args[1:]
	switch req.command {
	case "project", "task", "note", "spec", "requirement", "plan", "evidence", "git":
		if len(req.args) > 0 {
			req.command += " " + req.args[0]
			req.args = req.args[1:]
		}
	}
	if req.command == "note save" || req.command == "spec save" {
		flags := flag.NewFlagSet(req.command, flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		flags.IntVar(&req.expect, "expected", -1, "expected revision")
		if err := flags.Parse(req.args); err != nil || req.expect < 0 {
			return req, fmt.Errorf("%w: save requires --expected N with N >= 0", errUsage)
		}
		req.args = flags.Args()
	}
	b, ok := commands[req.command]
	if !ok || len(req.args) < b.min || (b.max >= 0 && len(req.args) > b.max) {
		return req, fmt.Errorf("%w: invalid command or arguments; see docket help", errUsage)
	}
	return req, nil
}

func execute(ctx context.Context, s *workspace.Store, root string, req request, in io.Reader) (any, error) {
	a := req.args
	switch req.command {
	case "init":
		return status{root}, nil
	case "project create":
		return s.CreateProject(ctx, a[0])
	case "project list":
		return s.ListProjects(ctx)
	case "project show":
		return s.ReadProject(ctx, a[0])
	case "task create":
		task, err := s.CreateDocket(ctx, a[0], a[1])
		return workspace.Task{ID: task.ID, Name: task.Name, ProjectID: task.ProjectID, State: "active"}, err
	case "task list":
		return s.ListTasks(ctx, optional(a, 0), false)
	case "task show":
		return s.ReadTask(ctx, a[0])
	case "note show", "spec show":
		var rev int
		if len(a) == 2 {
			var err error
			if rev, err = strconv.Atoi(a[1]); err != nil || rev <= 0 {
				return nil, fmt.Errorf("%w: revision must be a positive integer", errUsage)
			}
		}
		return s.ReadRevision(ctx, a[0], strings.Fields(req.command)[0], rev)
	case "note save", "spec save":
		body, err := readMarkdown(a[1], in)
		if err != nil {
			return nil, err
		}
		return s.SaveDocument(ctx, a[0], strings.Fields(req.command)[0], req.expect, body)
	case "search":
		return s.Search(ctx, a[0])
	case "resume":
		return s.Resume(ctx, a[0])
	case "requirement add", "plan add":
		return s.AddItem(ctx, a[0], strings.Fields(req.command)[0], a[1])
	case "plan done":
		return s.FinishPlanItem(ctx, a[0], a[1])
	case "evidence add":
		return s.AddManualEvidence(ctx, a[0], workspace.ManualEvidence{
			Source: a[1], Outcome: a[2], Description: a[3], Reference: optional(a, 4),
		})
	case "evidence link":
		return s.LinkGitEvidence(ctx, a[0], a[1], a[2], a[3])
	case "evidence links":
		return s.ListGitEvidence(ctx, a[0])
	case "git register":
		return s.RegisterGit(ctx, a[0], a[1])
	case "git observe":
		return s.ObserveGit(ctx, a[0])
	case "git show":
		return s.ReadGit(ctx, a[0])
	case "draft":
		return draft(ctx, s, a[0], a[1:])
	case "complete":
		return s.TransitionTask(ctx, a[0], "complete")
	case "archive":
		return s.TransitionTask(ctx, a[0], "archived")
	case "backup":
		return status{a[0]}, s.Backup(ctx, a[0])
	case "verify":
		return s.Verify(ctx)
	default:
		return nil, errUsage
	}
}

func optional(a []string, index int) string {
	if index < len(a) {
		return a[index]
	}
	return ""
}

func readMarkdown(path string, input io.Reader) (string, error) {
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		input = f
	}
	b, err := io.ReadAll(io.LimitReader(input, workspace.MaxDocumentBytes+1))
	if len(b) > workspace.MaxDocumentBytes {
		return "", fmt.Errorf("%w: Markdown exceeds %d bytes", workspace.ErrInvalid, workspace.MaxDocumentBytes)
	}
	return string(b), err
}

func draft(ctx context.Context, store *workspace.Store, task string, selected []string) (markdown, error) {
	resume, err := store.Resume(ctx, task)
	if err != nil {
		return "", err
	}
	input := report.DraftInput{Purpose: resume.Task.Name}
	for _, r := range resume.Requirements {
		input.Requirements = append(input.Requirements, report.Requirement{ID: r.ID, Revision: "1", Description: r.Description})
	}
	available := make(map[string]workspace.ManualEvidence, len(resume.Evidence))
	for _, e := range resume.Evidence {
		available[e.ID] = e
	}
	outcomes := map[string]report.Outcome{"passed": report.Passed, "failed": report.Failed, "not-run": report.NotRun, "unknown": report.Unknown}
	for _, id := range selected {
		e, ok := available[id]
		if !ok {
			return "", fmt.Errorf("%w: unknown or duplicate evidence %q for this task", workspace.ErrInvalid, id)
		}
		delete(available, id)
		input.SelectedEvidence = append(input.SelectedEvidence, report.Evidence{
			ID: e.ID, Source: "Manual: " + e.Source, Description: e.Description,
			Reference: e.Reference, RecordedAt: e.RecordedAt, Outcome: outcomes[e.Outcome],
		})
	}
	return markdown(report.RenderMRPR(input)), nil
}
