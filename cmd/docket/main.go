package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	docketmcp "github.com/0xkhdr/docket/internal/transport/mcp"
	"github.com/0xkhdr/docket/internal/workspace"
)

const usage = `Usage: docket [--help]
       docket --workspace DIR project add --path DIR
       docket --workspace DIR project list
       docket --workspace DIR git status PROJECT_ID
       docket --workspace DIR branch link DOCKET_ID
       docket --workspace DIR branch show DOCKET_ID
       docket --workspace DIR mcp serve --project ID [--contributor --actor ID]
       docket --workspace DIR jira search JQL
       docket --workspace DIR jira import PROJECT_ID ISSUE
       docket --workspace DIR jira show|history|refresh DOCKET_ID
       docket --workspace DIR jira diff DOCKET_ID FROM_REVISION TO_REVISION
       docket --workspace DIR jira draft DOCKET_ID SUMMARY
       docket --workspace DIR mr draft DOCKET_ID [--commit FULL_COMMIT_ID] [--markdown]
       docket --workspace DIR evidence add DOCKET_ID --description TEXT --outcome OUTCOME --commit FULL_COMMIT_ID
       docket --workspace DIR evidence list DOCKET_ID
       docket --workspace DIR standup DOCKET_ID --from YYYY-MM-DD --to YYYY-MM-DD [--markdown]
       docket --workspace DIR create --project ID --title TITLE
       docket --workspace DIR list --project ID [--archived]
       docket --workspace DIR archive|unarchive DOCKET_ID --expected VERSION --reason TEXT
       docket --workspace DIR stage DOCKET_ID --stage STAGE --expected VERSION --reason TEXT
       docket --workspace DIR flags DOCKET_ID --blocked true|false --paused true|false --expected VERSION --reason TEXT
       docket --workspace DIR show ID
       docket --workspace DIR resume DOCKET_ID
       docket --workspace DIR activity DOCKET_ID
       docket --workspace DIR search QUERY [--archived]
       docket --workspace DIR document save ID KIND --expected REVISION
       docket --workspace DIR document read ID KIND
       docket --workspace DIR document recoverable
       docket --workspace DIR backup DESTINATION
       docket --workspace DIR restore BACKUP_DIR
       docket --workspace DIR verify
       docket --workspace DIR export DOCKET_ID
       docket --workspace DIR decision propose DOCKET_ID --text TEXT --rationale TEXT
       docket --workspace DIR decision list DOCKET_ID
       docket --workspace DIR decision show DECISION_ID
       docket --workspace DIR decision revise DECISION_ID --expected VERSION --text TEXT --rationale TEXT
       docket --workspace DIR decision accept DECISION_ID --expected VERSION
       docket --workspace DIR KIND add DOCKET_ID --title TEXT [--body TEXT]
       docket --workspace DIR KIND list DOCKET_ID
       docket --workspace DIR KIND status DOCKET_ID RECORD_ID --expected VERSION --status STATUS
       docket --workspace DIR question answer DOCKET_ID RECORD_ID --expected VERSION --text TEXT

Docket is a local workspace for engineering tasks and context.
Commands return JSON on success. Document kinds are note and spec.
Document save reads Markdown from stdin. Use revision 0 for a new document.
Engineering record kinds are requirement, finding, question, and plan.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h")) {
		fmt.Fprint(stdout, usage)
		return 0
	}
	root := flag.NewFlagSet("docket", flag.ContinueOnError)
	root.SetOutput(stderr)
	dir := root.String("workspace", "", "workspace directory")
	root.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := root.Parse(args); err != nil {
		return 2
	}
	if rest := root.Args(); len(rest) >= 2 && rest[0] == "mcp" && rest[1] == "serve" {
		f := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
		f.SetOutput(stderr)
		project := f.String("project", "", "project ID")
		contributor := f.Bool("contributor", false, "enable project-scoped note contributions")
		actor := f.String("actor", "", "contributor audit identity")
		if f.Parse(rest[2:]) != nil || f.NArg() != 0 || *dir == "" || *project == "" {
			fmt.Fprintln(stderr, "docket: MCP requires --workspace DIR and --project ID")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := docketmcp.ServeStdio(ctx, *dir, *project,
			docketmcp.Config{Contributor: *contributor, ActorID: *actor}); err != nil && ctx.Err() == nil {
			fmt.Fprintln(stderr, "docket:", err)
			return 1
		}
		return 0
	}
	var action func(context.Context, *workspace.Store) (any, error)
	markdown := false
	open := workspace.OpenReadOnly
	switch args := root.Args(); {
	case len(args) == 2 && args[0] == "export":
		markdown = true
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return exportDocket(ctx, s, args[1])
		}
	case len(args) == 1 && args[0] == "verify":
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.VerifyIntegrity(ctx)
		}
	case len(args) >= 2 && (args[0] == "archive" || args[0] == "unarchive" || args[0] == "stage" || args[0] == "flags"):
		open = workspace.OpenExisting
		action = lifecycleCommand(args, stderr)
	case len(args) >= 2 && args[0] == "standup":
		f := flag.NewFlagSet("standup", flag.ContinueOnError)
		f.SetOutput(stderr)
		from := f.String("from", "", "inclusive UTC date")
		to := f.String("to", "", "exclusive UTC date")
		f.BoolVar(&markdown, "markdown", false, "output editable Markdown instead of JSON")
		if f.Parse(args[2:]) != nil || f.NArg() != 0 {
			break
		}
		start, startErr := time.Parse(time.DateOnly, *from)
		end, endErr := time.Parse(time.DateOnly, *to)
		if startErr == nil && endErr == nil && start.Before(end) {
			action = func(ctx context.Context, s *workspace.Store) (any, error) {
				return draftStandup(ctx, s, args[1], start, end)
			}
		}
	case len(args) >= 3 && args[0] == "mr" && args[1] == "draft":
		f := flag.NewFlagSet("mr draft", flag.ContinueOnError)
		f.SetOutput(stderr)
		commit := f.String("commit", "", "full commit ID to compare evidence against")
		f.BoolVar(&markdown, "markdown", false, "output editable Markdown instead of JSON")
		if f.Parse(args[3:]) == nil && f.NArg() == 0 && (*commit == "" || fullCommitID(*commit)) {
			action = func(ctx context.Context, s *workspace.Store) (any, error) {
				return draftReport(ctx, s, args[2], *commit)
			}
		}
	case len(args) >= 1 && args[0] == "evidence":
		var write bool
		action, write = evidenceCommand(args[1:], stderr)
		if write {
			open = workspace.Open
		}
	case len(args) >= 1 && args[0] == "jira":
		var write bool
		action, write = jiraCommand(args[1:])
		if write {
			open = workspace.Open
		} else if len(args) == 3 && args[1] == "search" {
			open = nil
		}
	case len(args) == 3 && args[0] == "branch" && args[1] == "link":
		open = workspace.Open
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return attachCurrentBranch(ctx, s, args[2])
		}
	case len(args) == 3 && args[0] == "branch" && args[1] == "show":
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return linkedBranch(ctx, s, args[2])
		}
	case len(args) == 2 && args[0] == "resume":
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.Resume(ctx, args[1])
		}
	case len(args) == 2 && args[0] == "activity":
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.Activity(ctx, args[1])
		}
	case len(args) >= 1 && (args[0] == "requirement" || args[0] == "finding" || args[0] == "question" || args[0] == "plan"):
		var write bool
		action, write = recordCommand(args, stderr)
		if write {
			open = workspace.Open
		}
	case len(args) == 3 && args[0] == "git" && args[1] == "status":
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return observeProject(ctx, s, args[2])
		}
	case len(args) == 2 && args[0] == "backup":
		open = workspace.OpenExisting
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return map[string]string{"destination": args[1]}, s.Backup(ctx, args[1])
		}
	case len(args) == 2 && args[0] == "restore":
		open = nil
		action = func(ctx context.Context, _ *workspace.Store) (any, error) {
			return map[string]string{"destination": *dir}, workspace.Restore(ctx, args[1], *dir)
		}
	case len(args) >= 1 && args[0] == "decision":
		var write bool
		action, write = decisionCommand(args[1:], stdin, stderr)
		if write {
			open = workspace.Open
		}
	case len(args) == 2 && args[0] == "document" && args[1] == "recoverable":
		open = workspace.Open
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			paths, err := s.RecoverableDocumentPaths(ctx)
			if paths == nil {
				paths = []string{}
			}
			return paths, err
		}
	case len(args) >= 2 && args[0] == "search":
		f := flag.NewFlagSet("search", flag.ContinueOnError)
		f.SetOutput(stderr)
		archived := f.Bool("archived", false, "search archived Dockets only")
		if f.Parse(args[2:]) == nil && f.NArg() == 0 {
			action = func(ctx context.Context, s *workspace.Store) (any, error) {
				if *archived {
					return s.SearchArchived(ctx, args[1])
				}
				return s.Search(ctx, args[1])
			}
		}
	case len(args) == 2 && args[0] == "project" && args[1] == "list":
		action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.ListProjects(ctx) }
	case len(args) >= 1 && args[0] == "list":
		f := flag.NewFlagSet("list", flag.ContinueOnError)
		f.SetOutput(stderr)
		project := f.String("project", "", "project ID")
		archived := f.Bool("archived", false, "list archived Dockets only")
		if f.Parse(args[1:]) == nil && f.NArg() == 0 && *project != "" {
			action = func(ctx context.Context, s *workspace.Store) (any, error) {
				if *archived {
					return s.ListArchivedDockets(ctx, *project)
				}
				return s.ListDockets(ctx, *project)
			}
		}
	case len(args) >= 2 && args[0] == "project" && args[1] == "add":
		open = workspace.Open
		f := flag.NewFlagSet("project add", flag.ContinueOnError)
		f.SetOutput(stderr)
		path := f.String("path", "", "project directory")
		if f.Parse(args[2:]) == nil && f.NArg() == 0 && *path != "" {
			action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.AddProject(ctx, *path) }
		}
	case len(args) >= 1 && args[0] == "create":
		open = workspace.Open
		f := flag.NewFlagSet("create", flag.ContinueOnError)
		f.SetOutput(stderr)
		project := f.String("project", "", "project ID")
		title := f.String("title", "", "Docket title")
		if f.Parse(args[1:]) == nil && f.NArg() == 0 && *project != "" && *title != "" {
			action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.Create(ctx, *project, *title) }
		}
	case len(args) == 2 && args[0] == "show":
		action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.Show(ctx, args[1]) }
	case len(args) == 4 && args[0] == "document" && args[1] == "read":
		action = func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.ReadDocument(ctx, args[2], args[3])
		}
	case len(args) >= 4 && args[0] == "document" && args[1] == "save":
		open = workspace.Open
		f := flag.NewFlagSet("document save", flag.ContinueOnError)
		f.SetOutput(stderr)
		expected := f.Int("expected", -1, "expected revision (0 for a new document)")
		if f.Parse(args[4:]) == nil && f.NArg() == 0 && *expected >= 0 {
			if *dir == "" {
				break
			}
			body, err := io.ReadAll(io.LimitReader(stdin, workspace.MaxDocumentBytes+1))
			if err != nil {
				fmt.Fprintln(stderr, "docket: read Markdown:", err)
				return 1
			}
			if len(body) > workspace.MaxDocumentBytes {
				fmt.Fprintf(stderr, "docket: Markdown exceeds %d bytes\n", workspace.MaxDocumentBytes)
				return 2
			}
			action = func(ctx context.Context, s *workspace.Store) (any, error) {
				return s.SaveDocument(ctx, args[2], args[3], *expected, string(body))
			}
		}
	}
	if *dir == "" || action == nil {
		fmt.Fprintln(stderr, "docket: invalid arguments; see docket --help")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var s *workspace.Store
	var err error
	if open != nil {
		s, err = open(ctx, *dir)
		if err == nil {
			defer s.Close()
		}
	}
	if err == nil {
		var result any
		result, err = action(ctx, s)
		if err == nil {
			if draft, ok := result.(markdownDraft); markdown && ok {
				_, err = fmt.Fprintln(stdout, draft.Markdown)
			} else {
				err = json.NewEncoder(stdout).Encode(result)
			}
		}
	}
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "docket:", err)
	switch {
	case errors.Is(err, workspace.ErrInvalid), errors.Is(err, workspace.ErrInvalidTransition):
		return 2
	case errors.Is(err, workspace.ErrNotFound):
		return 3
	case errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrDecisionConflict),
		errors.Is(err, workspace.ErrDecisionAccepted), errors.Is(err, workspace.ErrRecordConflict),
		errors.Is(err, workspace.ErrJiraStale), errors.Is(err, workspace.ErrDocketVersionConflict):
		return 4
	default:
		return 1
	}
}
