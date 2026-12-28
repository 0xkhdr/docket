package main

import (
	"errors"
	"testing"

	"github.com/0xkhdr/docket/internal/workspace"
)

func TestRefreshRequiresConfiguredImportedOrigin(t *testing.T) {
	t.Setenv("DOCKET_JIRA_SITE", "https://other.example")
	t.Setenv("DOCKET_JIRA_EMAIL", "user@example.invalid")
	t.Setenv("DOCKET_JIRA_TOKEN", "test-only")
	if _, err := sessionJiraClient("https://original.example"); !errors.Is(err, workspace.ErrInvalid) {
		t.Fatalf("mismatched origin accepted: %v", err)
	}
	t.Setenv("DOCKET_JIRA_SITE", "https://original.example:443/")
	if _, err := sessionJiraClient("https://original.example"); err != nil {
		t.Fatal(err)
	}
}
