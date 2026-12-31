// Package jira provides an optional, read-only Jira Cloud REST v3 adapter.
// It keeps credentials in memory and does not read environment variables or files.
package jira

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	issueFields = "summary,description,project,status,updated"
	maxBody     = 4 << 20
	maxToken    = 2048
	MaxPageSize = 50
)

var (
	sitePattern = regexp.MustCompile(`^https://[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.atlassian\.net/?$`)
	idPattern   = regexp.MustCompile(`^[0-9]{1,64}$`)
	keyPattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}-[0-9]{1,64}$`)
)

type Config struct {
	// SiteURL is the explicit HTTPS origin of a single *.atlassian.net tenant.
	SiteURL  string
	Email    string
	APIToken string
}

// Client is safe for concurrent use. Create it with New.
type Client struct {
	site, email, token string
	http               *http.Client
}

func New(config Config) (*Client, error) {
	if !sitePattern.MatchString(config.SiteURL) {
		return nil, &Error{Kind: InvalidInput}
	}
	if strings.TrimSpace(config.Email) == "" || strings.TrimSpace(config.APIToken) == "" ||
		strings.Contains(config.Email, ":") || strings.ContainsAny(config.Email+config.APIToken, "\r\n") {
		return nil, &Error{Kind: InvalidInput}
	}
	transport := &http.Transport{
		// No environment proxies or custom certificate exceptions.
		DialContext:            (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		TLSHandshakeTimeout:    3 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true,
	}
	return &Client{
		site: strings.TrimSuffix(config.SiteURL, "/"), email: config.Email, token: config.APIToken,
		http: &http.Client{
			Transport:     transport,
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Read fetches a single issue by stable numeric ID or issue key.
func (c *Client) Read(ctx context.Context, ref string) (Issue, error) {
	byID := idPattern.MatchString(ref)
	if !byID && !keyPattern.MatchString(ref) {
		return Issue{}, &Error{Kind: InvalidInput}
	}
	var wire wireIssue
	if err := c.get(ctx, "/rest/api/3/issue/"+ref, nil, &wire); err != nil {
		return Issue{}, err
	}
	if byID && wire.ID != ref {
		return Issue{}, &Error{Kind: InvalidResponse}
	}
	return c.normalize(wire)
}

type SearchQuery struct {
	JQL string
	// Limit defaults to 25 and cannot exceed MaxPageSize.
	Limit int
	// NextPageToken is opaque. Use it with the same JQL on the next call.
	NextPageToken string
}

type Page struct {
	Issues []Issue
	// An empty token indicates the last page.
	NextPageToken string
}

// Search fetches exactly one page. It does not retry or automatically traverse tokens.
func (c *Client) Search(ctx context.Context, query SearchQuery) (Page, error) {
	if strings.TrimSpace(query.JQL) == "" || len(query.JQL) > 4096 ||
		query.Limit < 0 || query.Limit > MaxPageSize || len(query.NextPageToken) > maxToken {
		return Page{}, &Error{Kind: InvalidInput}
	}
	if query.Limit == 0 {
		query.Limit = 25
	}
	params := url.Values{"jql": {query.JQL}, "maxResults": {strconv.Itoa(query.Limit)}}
	if query.NextPageToken != "" {
		params.Set("nextPageToken", query.NextPageToken)
	}
	var wire struct {
		Issues        []wireIssue
		IsLast        *bool
		NextPageToken string
	}
	if err := c.get(ctx, "/rest/api/3/search/jql", params, &wire); err != nil {
		return Page{}, err
	}
	token := wire.NextPageToken
	if wire.Issues == nil || len(wire.Issues) > query.Limit || len(token) > maxToken ||
		(wire.IsLast != nil && *wire.IsLast != (token == "")) ||
		(token != "" && token == query.NextPageToken) {
		return Page{}, &Error{Kind: InvalidResponse}
	}
	page := Page{Issues: make([]Issue, 0, len(wire.Issues)), NextPageToken: token}
	for _, raw := range wire.Issues {
		issue, err := c.normalize(raw)
		if err != nil {
			return Page{}, err
		}
		page.Issues = append(page.Issues, issue)
	}
	return page, nil
}

func (c *Client) get(ctx context.Context, path string, params url.Values, dst any) error {
	if params == nil {
		params = make(url.Values)
	}
	params.Set("fields", issueFields)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.site+path+"?"+params.Encode(), nil)
	if err != nil {
		return &Error{Kind: InvalidInput}
	}
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(c.email, c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return transportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp)
	}
	if resp.ContentLength > maxBody {
		return &Error{Kind: ResponseTooLarge}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return transportError(err)
	}
	if len(body) > maxBody {
		return &Error{Kind: ResponseTooLarge}
	}
	if json.Unmarshal(body, dst) != nil {
		return &Error{Kind: InvalidResponse}
	}
	return nil
}

func transportError(err error) *Error {
	result := &Error{Kind: Unavailable}
	switch {
	case errors.Is(err, context.Canceled):
		result.cause = context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		result.cause = context.DeadlineExceeded
	}
	return result
}
