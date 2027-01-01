package main

import (
	"context"
	"os"

	"github.com/0xkhdr/docket/internal/jira"
	"github.com/0xkhdr/docket/internal/workspace"
)

func runJira(ctx context.Context, store *workspace.Store, req request) (workspace.JiraSource, error) {
	a := req.args
	var source workspace.JiraSource
	var err error
	var site string
	if req.command == "jira import" {
		site = a[1]
	} else {
		source, err = store.ReadJira(ctx, a[0])
		if err != nil || req.command == "jira show" {
			return source, err
		}
		site = source.Issue.SiteURL
	}
	client, err := jira.New(jira.Config{
		SiteURL: site, Email: os.Getenv("DOCKET_JIRA_EMAIL"), APIToken: os.Getenv("DOCKET_JIRA_TOKEN"),
	})
	if err != nil {
		return source, err
	}
	if req.command == "jira import" {
		return store.ImportJira(ctx, a[0], a[2], client)
	}
	return store.RefreshJira(ctx, a[0], site, client)
}
