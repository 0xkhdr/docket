package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/0xkhdr/docket/internal/integrations/jira"
	"github.com/0xkhdr/docket/internal/workspace"
)

func jiraCommand(args []string) (action func(context.Context, *workspace.Store) (any, error), write bool) {
	if len(args) == 4 && args[0] == "diff" {
		from, fromErr := strconv.ParseInt(args[2], 10, 64)
		to, toErr := strconv.ParseInt(args[3], 10, 64)
		if fromErr == nil && toErr == nil && from > 0 && to > 0 {
			return func(ctx context.Context, s *workspace.Store) (any, error) {
				return s.DiffJiraSnapshots(ctx, args[1], from, to)
			}, false
		}
	}
	if len(args) == 3 && args[0] == "draft" {
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.DraftJiraUpdate(ctx, args[1], args[2])
		}, false
	}
	if len(args) == 2 && args[0] == "history" {
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.ListJiraSnapshots(ctx, args[1])
		}, false
	}
	if len(args) == 2 && args[0] == "show" {
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			return s.GetJiraSource(ctx, args[1])
		}, false
	}
	if len(args) == 2 && args[0] == "search" {
		return func(ctx context.Context, _ *workspace.Store) (any, error) {
			c, err := sessionJiraClient("")
			if err != nil {
				return nil, err
			}
			return c.Search(ctx, jira.SearchQuery{JQL: args[1], Limit: 50})
		}, false
	}
	if len(args) == 3 && args[0] == "import" {
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			if _, err := s.Project(ctx, args[1]); err != nil {
				return nil, err
			}
			c, err := sessionJiraClient("")
			if err != nil {
				return nil, err
			}
			issue, err := c.Read(ctx, args[2])
			if err != nil {
				return nil, err
			}
			source, created, err := s.ImportJira(ctx, args[1], jiraInput(issue))
			return struct {
				workspace.JiraSource
				Created bool `json:"created"`
			}{source, created}, err
		}, true
	}
	if len(args) == 2 && args[0] == "refresh" {
		return func(ctx context.Context, s *workspace.Store) (any, error) {
			source, err := s.GetJiraSource(ctx, args[1])
			if err != nil {
				return nil, err
			}
			c, err := sessionJiraClient(source.Latest.Instance)
			if err != nil {
				return nil, err
			}
			issue, err := c.Read(ctx, source.Latest.IssueID)
			if err != nil {
				return nil, err
			}
			source, changed, err := s.RefreshJira(ctx, args[1], jiraInput(issue))
			return struct {
				workspace.JiraSource
				Changed bool `json:"changed"`
			}{source, changed}, err
		}, true
	}
	return nil, false
}

func sessionJiraClient(expectedSite string) (*jira.Client, error) {
	site := os.Getenv("DOCKET_JIRA_SITE")
	if expectedSite != "" {
		actual, err := url.Parse(site)
		if err != nil || actual.Scheme != "https" || actual.User != nil ||
			!strings.EqualFold("https://"+strings.TrimSuffix(actual.Host, ":443"), expectedSite) {
			return nil, fmt.Errorf("%w: DOCKET_JIRA_SITE must match the imported Jira origin", workspace.ErrInvalid)
		}
	}
	c, err := jira.New(jira.Config{
		SiteURL: site, Email: os.Getenv("DOCKET_JIRA_EMAIL"), APIToken: os.Getenv("DOCKET_JIRA_TOKEN"),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: configure DOCKET_JIRA_SITE, DOCKET_JIRA_EMAIL and DOCKET_JIRA_TOKEN", workspace.ErrInvalid)
	}
	return c, nil
}

func jiraInput(issue jira.Issue) workspace.JiraIssueInput {
	return workspace.JiraIssueInput{
		Instance: issue.SiteURL, IssueID: issue.SourceID, Key: issue.Key,
		Title: issue.Title, Status: issue.Status, DescriptionADF: issue.DescriptionADF, UpdatedAt: issue.UpdatedAt,
	}
}
