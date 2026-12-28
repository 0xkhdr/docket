package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{name: "no arguments"},
		{name: "help", args: []string{"--help"}},
		{name: "short help", args: []string{"-h"}},
		{name: "unknown", args: []string{"unknown"}, code: 2},
		{name: "extra arguments", args: []string{"--help", "extra"}, code: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(tc.args, &stdout, &stderr); got != tc.code {
				t.Fatalf("exit code = %d, want %d", got, tc.code)
			}
			if tc.code == 0 {
				if !strings.HasPrefix(stdout.String(), "Usage: docket") || stderr.Len() != 0 {
					t.Fatalf("stdout = %q, stderr = %q", &stdout, &stderr)
				}
			} else if stdout.Len() != 0 || !strings.Contains(stderr.String(), "docket --help") {
				t.Fatalf("stdout = %q, stderr = %q", &stdout, &stderr)
			}
		})
	}
}
