package jira

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fixtureIssue = `{"id":"10001","key":"NEW-7","fields":{
	"summary":"Check import","description":{"type":"doc","version":1,"content":[{"type":"unknown","attrs":{"value":"preserved"}}]},
	"project":{"id":"101","key":"NEW"},"status":{"name":"To Do"},"updated":"2026-01-02T03:04:05.123+0200"
}}`

func fixtureClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	client, err := New(Config{SiteURL: server.URL, Email: "fixture@example.test", APIToken: "fixture-token"})
	if err != nil {
		t.Fatal(err)
	}
	transport := client.http.Transport.(*http.Transport)
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	t.Cleanup(transport.CloseIdleConnections)
	return client, server
}

func TestSearchAndRead(t *testing.T) {
	const jql = `project = "NEW" AND summary ~ "a+b & c"`
	const cursor = "next+/= &"
	client, server := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		email, token, ok := r.BasicAuth()
		q := r.URL.Query()
		if !ok || email != "fixture@example.test" || token != "fixture-token" ||
			r.Method != http.MethodGet || r.Header.Get("Accept") != "application/json" || q.Get("fields") != issueFields {
			t.Error("unexpected request method, headers, or fields")
		}
		switch r.URL.Path {
		case "/rest/api/3/search/jql":
			if q.Get("jql") != jql || q.Get("maxResults") != "1" {
				t.Error("unexpected search query")
			}
			switch q.Get("nextPageToken") {
			case "":
				fmt.Fprintf(w, `{"issues":[%s],"isLast":false,"nextPageToken":%q}`, fixtureIssue, cursor)
			case cursor:
				io.WriteString(w, `{"issues":[],"isLast":true}`)
			default:
				t.Error("unexpected cursor")
			}
		case "/rest/api/3/issue/OLD-7", "/rest/api/3/issue/10001":
			io.WriteString(w, fixtureIssue)
		default:
			t.Error("unexpected path")
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()
	page, err := client.Search(ctx, SearchQuery{JQL: jql, Limit: 1})
	if err != nil || len(page.Issues) != 1 || page.NextPageToken != cursor {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	last, err := client.Search(ctx, SearchQuery{JQL: jql, Limit: 1, NextPageToken: page.NextPageToken})
	if err != nil || len(last.Issues) != 0 || last.NextPageToken != "" {
		t.Fatalf("last page = %+v, %v", last, err)
	}
	for _, ref := range []string{"OLD-7", "10001"} {
		issue, err := client.Read(ctx, ref)
		if err != nil || issue.SourceID != "10001" || issue.Key != "NEW-7" || issue.ProjectID != "101" ||
			issue.ProjectKey != "NEW" || issue.Title != "Check import" || issue.Status != "To Do" ||
			issue.UpdatedAt.Format(time.RFC3339Nano) != "2026-01-02T01:04:05.123Z" ||
			issue.SiteURL != server.URL || issue.URL != server.URL+"/browse/NEW-7" ||
			!strings.Contains(string(issue.DescriptionADF), `"value":"preserved"`) {
			t.Fatalf("read %s = %+v, %v", ref, issue, err)
		}
	}
}

func TestRejectConfigAndInputs(t *testing.T) {
	for _, site := range []string{"http://example.test", "https://user:secret@example.test",
		"https://example.test/path", "https://example.test?", "https://example.test#", "https:///"} {
		if _, err := New(Config{SiteURL: site, Email: "test", APIToken: "test"}); err == nil {
			t.Errorf("accepted invalid site %q", site)
		}
	}
	client, _ := fixtureClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	if _, err := client.Read(context.Background(), "../search"); err == nil {
		t.Error("accepted an invalid issue reference")
	}
	if _, err := client.Search(context.Background(), SearchQuery{JQL: "project = NEW", Limit: 51}); err == nil {
		t.Error("accepted an oversized page")
	}
}

func TestNeverFollowsRedirects(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirected.Add(1)
	}))
	defer target.Close()
	for _, location := range []string{"/destination", target.URL, strings.Replace(target.URL, "https:", "http:", 1)} {
		client, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/destination" {
				redirected.Add(1)
				return
			}
			http.Redirect(w, r, location, http.StatusFound)
		})
		_, err := client.Read(context.Background(), "NEW-7")
		var status *HTTPError
		if !errors.As(err, &status) || status.StatusCode != 302 {
			t.Fatalf("redirect error = %v", err)
		}
	}
	if redirected.Load() != 0 {
		t.Fatal("followed a redirect")
	}
}

func TestTypedErrors(t *testing.T) {
	for _, status := range []int{401, 403, 429, 503, 404} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			client, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Retry-After", "12")
				w.WriteHeader(status)
				io.WriteString(w, "private upstream detail")
			})
			_, err := client.Read(context.Background(), "NEW-7")
			if err == nil || strings.Contains(err.Error(), "private upstream detail") {
				t.Fatalf("unsafe or missing error: %v", err)
			}
			var auth *AuthError
			var limit *RateLimitError
			var offline *OfflineError
			var other *HTTPError
			switch status {
			case 401, 403:
				if !errors.As(err, &auth) || auth.StatusCode != status {
					t.Fatal(err)
				}
			case 429:
				if !errors.As(err, &limit) || limit.RetryAfter != 12*time.Second {
					t.Fatal(err)
				}
			case 503:
				if !errors.As(err, &offline) || offline.StatusCode != status || calls.Load() != 2 {
					t.Fatalf("offline error = %v, calls = %d", err, calls.Load())
				}
				return
			case 404:
				if !errors.As(err, &other) || other.StatusCode != status {
					t.Fatal(err)
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("calls = %d, want 1", calls.Load())
			}
		})
	}
}

func TestUnavailableAndDeadline(t *testing.T) {
	client, server := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := client.Read(ctx, "NEW-7")
	var offline *OfflineError
	if !errors.As(err, &offline) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline error = %v", err)
	}
	server.Close()
	_, err = client.Read(context.Background(), "NEW-7")
	if !errors.As(err, &offline) || offline.StatusCode != 0 {
		t.Fatalf("disconnected error = %v", err)
	}
}

func TestBoundedAndInvalidResponses(t *testing.T) {
	t.Run("streamed oversize", func(t *testing.T) {
		client, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			io.WriteString(w, strings.Repeat(" ", maxBodyBytes+1))
		})
		if _, err := client.Read(context.Background(), "NEW-7"); err == nil || !strings.Contains(err.Error(), "size limit") {
			t.Fatalf("oversize error = %v", err)
		}
	})
	for _, body := range []string{fixtureIssue + `{}`, `{"id":"10001","key":"NEW-7"}`, fixtureIssue} {
		client, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		if _, err := client.Read(context.Background(), "10002"); !errors.Is(err, errInvalidResponse) {
			t.Fatalf("invalid response error = %v", err)
		}
	}
	client, _ := fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"issues":[],"isLast":false}`)
	})
	if _, err := client.Search(context.Background(), SearchQuery{JQL: "project = NEW", Limit: 1}); !errors.Is(err, errInvalidResponse) {
		t.Fatalf("missing cursor error = %v", err)
	}
}
