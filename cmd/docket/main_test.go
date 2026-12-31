package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONErrors(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	for _, tc := range []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"unknown command", []string{"--json", "wat"}, 2, "usage"},
		{"unknown global flag before json", []string{"--wat", "--json", "init"}, 2, "usage"},
		{"explicit empty workspace", []string{"--json", "--workspace=", "verify"}, 2, "usage"},
		{"save without expected", []string{"--json", "note", "save", "owner", "-"}, 2, "usage"},
		{"missing workspace", []string{"--workspace", root, "--json", "verify"}, 4, "not_found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			exit := run(t.Context(), tc.args, strings.NewReader(""), &out, &stderr)
			var got struct{ Error failure }
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Error.Code != tc.code || exit != tc.exit || stderr.Len() != 0 {
				t.Fatalf("exit=%d stdout=%q stderr=%q", exit, &out, &stderr)
			}
		})
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("verify created a workspace or encountered an unexpected error: %v", err)
	}
}

func TestWorkspaceDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "relative")
	got, err := defaultWorkspace()
	if want := filepath.Join(home, ".local", "share", "docket"); err != nil || got != want {
		t.Fatalf("defaultWorkspace = %q, %v; want %q", got, err, want)
	}
}
