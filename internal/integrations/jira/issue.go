package jira

import (
	"encoding/json"
	"strings"
	"time"
)

// Issue is the minimal Jira Cloud issue projection. SourceID is stable within
// SiteURL; use the pair for source identity, not the mutable Key. ProjectID and
// ProjectKey report the resolved project so callers can check their scope.
//
// DescriptionADF preserves fields.description as Atlassian Document Format
// JSON rather than dropping unsupported rich-text nodes. Null/missing maps to
// nil. Comments, acceptance criteria custom fields, and revisions are not fetched.
type Issue struct {
	SiteURL        string
	SourceID       string
	Key            string
	URL            string
	ProjectID      string
	ProjectKey     string
	Title          string
	DescriptionADF json.RawMessage
	Status         string
	UpdatedAt      time.Time
}

type wireIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary     string          `json:"summary"`
		Description json.RawMessage `json:"description"`
		Updated     string          `json:"updated"`
		Status      struct {
			Name string `json:"name"`
		} `json:"status"`
		Project struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		} `json:"project"`
	} `json:"fields"`
}

func (c *Client) normalize(raw wireIssue) (Issue, error) {
	fields := raw.Fields
	if !remoteID.MatchString(raw.ID) || !issueRef.MatchString(raw.Key) || remoteID.MatchString(raw.Key) ||
		!remoteID.MatchString(fields.Project.ID) || strings.TrimSpace(fields.Project.Key) == "" ||
		strings.TrimSpace(fields.Summary) == "" || strings.TrimSpace(fields.Status.Name) == "" {
		return Issue{}, errInvalidResponse
	}
	updated, err := time.Parse(time.RFC3339Nano, fields.Updated)
	if err != nil {
		updated, err = time.Parse("2006-01-02T15:04:05.999999999-0700", fields.Updated)
		if err != nil {
			return Issue{}, errInvalidResponse
		}
	}
	description := fields.Description
	if string(description) == "null" {
		description = nil
	}
	if len(description) != 0 {
		var doc struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(description, &doc) != nil || doc.Type != "doc" {
			return Issue{}, errInvalidResponse
		}
	}
	browse := c.site
	browse.Path = "/browse/" + raw.Key
	return Issue{
		SiteURL: c.site.String(), SourceID: raw.ID, Key: raw.Key, URL: browse.String(),
		ProjectID: fields.Project.ID, ProjectKey: fields.Project.Key, Title: fields.Summary,
		DescriptionADF: description, Status: fields.Status.Name, UpdatedAt: updated.UTC(),
	}, nil
}
