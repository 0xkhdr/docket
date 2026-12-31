package jira

import (
	"encoding/json"
	"time"
)

type DescriptionState string

const (
	DescriptionUnavailable DescriptionState = "unavailable" // Field omitted; cause unknown.
	DescriptionNull        DescriptionState = "null"        // Jira explicitly returned null.
	DescriptionADF         DescriptionState = "adf"         // Recognized ADF v1 envelope, not rendered or interpreted.
	DescriptionUnsupported DescriptionState = "unsupported" // Present, but not a recognized ADF envelope.
)

type Description struct {
	State DescriptionState
	// Raw preserves the supplied JSON, including unknown ADF nodes and attributes.
	// It is nil when omitted.
	Raw json.RawMessage
}

type Issue struct {
	SiteURL, URL  string
	SourceID, Key string
	// Nil optional scalars mean missing or null, not an empty value.
	Title, ProjectID, ProjectKey, Status *string
	UpdatedAt                            *time.Time
	Description                          Description
}

type wireIssue struct {
	ID, Key string
	Fields  *struct {
		Summary, Updated *string
		Description      json.RawMessage
		Project          *struct{ ID, Key *string }
		Status           *struct{ Name *string }
	}
}

func (c *Client) normalize(raw wireIssue) (Issue, error) {
	if !idPattern.MatchString(raw.ID) || !keyPattern.MatchString(raw.Key) || raw.Fields == nil {
		return Issue{}, &Error{Kind: InvalidResponse}
	}
	f := raw.Fields
	issue := Issue{
		SiteURL: c.site, URL: c.site + "/browse/" + raw.Key,
		SourceID: raw.ID, Key: raw.Key, Title: f.Summary,
		Description: normalizeDescription(f.Description),
	}
	if f.Project != nil {
		issue.ProjectID, issue.ProjectKey = f.Project.ID, f.Project.Key
	}
	if f.Status != nil {
		issue.Status = f.Status.Name
	}
	if f.Updated != nil {
		updated, err := time.Parse(time.RFC3339Nano, *f.Updated)
		if err != nil {
			updated, err = time.Parse("2006-01-02T15:04:05.999999999-0700", *f.Updated)
		}
		if err != nil {
			return Issue{}, &Error{Kind: InvalidResponse}
		}
		utc := updated.UTC()
		issue.UpdatedAt = &utc
	}
	return issue, nil
}

func normalizeDescription(raw json.RawMessage) Description {
	d := Description{Raw: raw}
	switch string(raw) {
	case "":
		d.State = DescriptionUnavailable
	case "null":
		d.State = DescriptionNull
	default:
		d.State = DescriptionUnsupported
		var doc struct {
			Type    string
			Version int
			Content []json.RawMessage
		}
		if json.Unmarshal(raw, &doc) == nil && doc.Type == "doc" && doc.Version == 1 && doc.Content != nil {
			d.State = DescriptionADF
		}
	}
	return d
}
