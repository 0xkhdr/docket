package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/mattn/go-isatty"
)

var errApprovalConfirmation = errors.New("decision approval was not confirmed")

func interactiveInput(in io.Reader) bool {
	file, ok := in.(*os.File)
	return ok && isatty.IsTerminal(file.Fd())
}

// confirmDecision is invoked only with interactive input. Quote all persisted
// text so terminal controls or embedded prompts cannot change the confirmation.
func confirmDecision(in io.Reader, out io.Writer, id string, revision int64, text, rationale string) error {
	token := "accept " + id + " " + strconv.FormatInt(revision, 10)
	if _, err := fmt.Fprintf(out, "Decision %q, revision %d\nText: %q\nRationale: %q\nType %q to confirm: ",
		id, revision, text, rationale, token); err != nil {
		return err
	}
	reader := bufio.NewReader(io.LimitReader(in, int64(len(token)+2)))
	line, err := reader.ReadString('\n')
	if err != nil || strings.TrimSuffix(line, "\n") != token {
		return errApprovalConfirmation
	}
	return nil
}
