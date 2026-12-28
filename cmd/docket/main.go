package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/0xkhdr/docket/internal/workspace"
)

const usage = `Usage: docket [--help]
       docket --workspace DIR project add --path DIR
       docket --workspace DIR create --project ID --title TITLE
       docket --workspace DIR show ID

Docket is a local workspace for engineering tasks and context.
Commands return JSON on success.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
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
	var action func(context.Context, *workspace.Store) (any, error)
	switch args := root.Args(); {
	case len(args) >= 2 && args[0] == "project" && args[1] == "add":
		f := flag.NewFlagSet("project add", flag.ContinueOnError)
		f.SetOutput(stderr)
		path := f.String("path", "", "project directory")
		if f.Parse(args[2:]) == nil && f.NArg() == 0 && *path != "" {
			action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.AddProject(ctx, *path) }
		}
	case len(args) >= 1 && args[0] == "create":
		f := flag.NewFlagSet("create", flag.ContinueOnError)
		f.SetOutput(stderr)
		project := f.String("project", "", "project ID")
		title := f.String("title", "", "Docket title")
		if f.Parse(args[1:]) == nil && f.NArg() == 0 && *project != "" && *title != "" {
			action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.Create(ctx, *project, *title) }
		}
	case len(args) == 2 && args[0] == "show":
		action = func(ctx context.Context, s *workspace.Store) (any, error) { return s.Show(ctx, args[1]) }
	}
	if *dir == "" || action == nil {
		fmt.Fprintln(stderr, "docket: invalid arguments; see docket --help")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := workspace.Open(ctx, *dir)
	if err == nil {
		defer s.Close()
		var result any
		result, err = action(ctx, s)
		if err == nil {
			err = json.NewEncoder(stdout).Encode(result)
		}
	}
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "docket:", err)
	switch {
	case errors.Is(err, workspace.ErrInvalid):
		return 2
	case errors.Is(err, workspace.ErrNotFound):
		return 3
	default:
		return 1
	}
}
