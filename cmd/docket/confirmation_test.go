package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestDecisionConfirmation(t *testing.T) {
	for _, input := range []string{"yes\n", "accept abc 1\n", "accept abc 2", "accept abc 2\n"} {
		var prompt bytes.Buffer
		err := confirmDecision(strings.NewReader(input), &prompt, "abc", 2, "text\x1b[2J", "why")
		if input == "accept abc 2\n" {
			if err != nil {
				t.Fatal(err)
			}
		} else if !errors.Is(err, errApprovalConfirmation) {
			t.Fatalf("unexpected confirmation for %q: %v", input, err)
		}
		if strings.ContainsRune(prompt.String(), '\x1b') {
			t.Fatal("unescaped terminal control in prompt")
		}
	}
	if interactiveInput(strings.NewReader("accept abc 2\n")) {
		t.Fatal("piped input is not interactive approval")
	}
}
