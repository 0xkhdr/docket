// Package jira provides read-only access to the Jira Cloud REST API v3.
// Cloud is a candidate deployment until confirmed by the project owner.
package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	requestTimeout = 10 * time.Second
	maxBodyBytes   = 2 << 20
	maxPageSize    = 50
	issueFields    = "summary,description,status,project,updated"
)

var (
	issueRef = regexp.MustCompile(`^(?:[0-9]{1,32}|[A-Za-z][A-Za-z0-9_]{0,63}-[0-9]{1,32})$`)
	remoteID = regexp.MustCompile(`^[0-9]{1,32}$`)
)

// Config identifies a Jira Cloud site origin and its Basic auth credentials.
// SiteURL must be an HTTPS origin without a path, query, or credentials.
type Config struct {
	SiteURL  string
	Email    string
	APIToken string
}

// Client is safe for concurrent use. It exposes only issue search and read.
type Client struct {
	site  url.URL
	email string
	token string
	http  *http.Client
}

// New validates configuration without contacting Jira.
func New(config Config) (*Client, error) {
	site, err := url.Parse(config.SiteURL)
	if err != nil || site.Scheme != "https" || site.Hostname() == "" || site.User != nil ||
		site.RawQuery != "" || site.ForceQuery || strings.Contains(config.SiteURL, "#") ||
		(site.EscapedPath() != "" && site.EscapedPath() != "/") {
		return nil, errors.New("jira: site URL must be an HTTPS origin")
	}
	if strings.TrimSpace(config.Email) == "" || strings.Contains(config.Email, ":") ||
		strings.TrimSpace(config.APIToken) == "" {
		return nil, errors.New("jira: email and API token are required")
	}
	site.Path = ""
	return &Client{
		site: *site, email: config.Email, token: config.APIToken,
		http: &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				DialContext:            (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
				TLSHandshakeTimeout:    3 * time.Second,
				ResponseHeaderTimeout:  5 * time.Second,
				MaxResponseHeaderBytes: 64 << 10,
				MaxConnsPerHost:        8,
				MaxIdleConnsPerHost:    2,
				IdleConnTimeout:        30 * time.Second,
			},
		},
	}, nil
}

// SearchQuery describes one enhanced JQL search page. Limit must be 1–50.
// Pass the previous page's NextPageToken to continue the same query.
type SearchQuery struct {
	JQL           string
	Limit         int
	NextPageToken string
}

// Page is one bounded search result. An empty NextPageToken means completion.
type Page struct {
	Issues        []Issue
	NextPageToken string
}

// Search executes one read-only JQL page; it never follows pagination automatically.
func (c *Client) Search(ctx context.Context, query SearchQuery) (Page, error) {
	if strings.TrimSpace(query.JQL) == "" || len(query.JQL) > 4096 ||
		query.Limit < 1 || query.Limit > maxPageSize || len(query.NextPageToken) > 4096 {
		return Page{}, errors.New("jira: expected nonempty JQL, a limit of 1–50, and a bounded page token")
	}
	params := url.Values{"jql": {query.JQL}, "maxResults": {strconv.Itoa(query.Limit)}, "fields": {issueFields}}
	if query.NextPageToken != "" {
		params.Set("nextPageToken", query.NextPageToken)
	}
	var result struct {
		Issues        []wireIssue `json:"issues"`
		NextPageToken string      `json:"nextPageToken"`
		IsLast        *bool       `json:"isLast"`
	}
	if err := c.get(ctx, "/rest/api/3/search/jql", params, &result); err != nil {
		return Page{}, err
	}
	if result.Issues == nil || len(result.Issues) > query.Limit || len(result.NextPageToken) > 4096 ||
		(result.NextPageToken != "" && result.NextPageToken == query.NextPageToken) ||
		(result.IsLast != nil && *result.IsLast != (result.NextPageToken == "")) {
		return Page{}, errInvalidResponse
	}
	page := Page{Issues: make([]Issue, 0, len(result.Issues)), NextPageToken: result.NextPageToken}
	for _, raw := range result.Issues {
		issue, err := c.normalize(raw)
		if err != nil {
			return Page{}, err
		}
		page.Issues = append(page.Issues, issue)
	}
	return page, nil
}

// Read retrieves one issue by stable Jira ID or display key. Use the ID for
// refreshes, since display keys can change.
func (c *Client) Read(ctx context.Context, idOrKey string) (Issue, error) {
	if !issueRef.MatchString(idOrKey) {
		return Issue{}, errors.New("jira: expected an issue ID or key")
	}
	var raw wireIssue
	if err := c.get(ctx, "/rest/api/3/issue/"+idOrKey, url.Values{"fields": {issueFields}}, &raw); err != nil {
		return Issue{}, err
	}
	if remoteID.MatchString(idOrKey) && raw.ID != idOrKey {
		return Issue{}, errInvalidResponse
	}
	return c.normalize(raw)
}

// AuthError indicates Jira rejected authentication or authorization.
type AuthError struct{ StatusCode int }

func (e *AuthError) Error() string { return fmt.Sprintf("jira: access denied (HTTP %d)", e.StatusCode) }

// RateLimitError indicates HTTP 429. RetryAfter is zero if absent, invalid, or elapsed.
type RateLimitError struct{ RetryAfter time.Duration }

func (*RateLimitError) Error() string { return "jira: rate limited (HTTP 429)" }

// OfflineError indicates failed transport, an interrupted response, or an
// upstream 5xx response. It does not imply that an issue was removed.
type OfflineError struct {
	StatusCode int // zero when no upstream status is available
	cause      error
}

func (e *OfflineError) Error() string {
	switch {
	case e.StatusCode != 0:
		return fmt.Sprintf("jira: upstream unavailable (HTTP %d)", e.StatusCode)
	case e.cause != nil:
		return "jira: request unavailable: " + e.cause.Error()
	default:
		return "jira: request unavailable"
	}
}

func (e *OfflineError) Unwrap() error { return e.cause }

// HTTPError is an unexpected response status, including redirects and 404
// (which may also mean the caller lacks issue visibility).
type HTTPError struct{ StatusCode int }

func (e *HTTPError) Error() string {
	return fmt.Sprintf("jira: unexpected HTTP status %d", e.StatusCode)
}

var errInvalidResponse = errors.New("jira: invalid response")

func (c *Client) get(ctx context.Context, path string, params url.Values, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	endpoint := c.site
	endpoint.Path, endpoint.RawQuery = path, params.Encode()
	err := c.getOnce(ctx, endpoint.String(), dst)
	var offline *OfflineError
	if errors.As(err, &offline) && (offline.StatusCode == 502 || offline.StatusCode == 503 || offline.StatusCode == 504) {
		// Back off once for gateway failures, within the original deadline.
		timer := time.NewTimer(200 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return &OfflineError{cause: ctx.Err()}
		case <-timer.C:
			return c.getOnce(ctx, endpoint.String(), dst)
		}
	}
	return err
}

func (c *Client) getOnce(ctx context.Context, endpoint string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("jira: invalid request URL")
	}
	req.SetBasicAuth(c.email, c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return &OfflineError{cause: ctx.Err()}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return &AuthError{StatusCode: resp.StatusCode}
	case http.StatusTooManyRequests:
		return &RateLimitError{RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
	default:
		if resp.StatusCode >= 500 && resp.StatusCode <= 599 {
			return &OfflineError{StatusCode: resp.StatusCode}
		}
		return &HTTPError{StatusCode: resp.StatusCode}
	}
	if resp.ContentLength > maxBodyBytes {
		return errors.New("jira: response exceeds size limit")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return &OfflineError{cause: ctx.Err()}
	}
	if len(body) > maxBodyBytes {
		return errors.New("jira: response exceeds size limit")
	}
	if json.Unmarshal(body, dst) != nil {
		return errInvalidResponse
	}
	return nil
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		return time.Duration(min(seconds, int64((1<<63-1)/time.Second))) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil && when.After(now) {
		return when.Sub(now)
	}
	return 0
}
