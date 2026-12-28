package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `Usage: docket [--help]

Docket is a local workspace for engineering tasks and context.

Only help is available in this foundation build.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h")) {
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "docket: unknown arguments; see docket --help\n")
	return 2
}
