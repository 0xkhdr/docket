package jira

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const site = "https://fixture.atlassian.net"
const sample = `{"id":"10001","key":"NEW-7","fields":{"summary":"Title","updated":"2026-01-02T03:04:05.123+0200","project":{"id":"101","key":"NEW"},"status":{"name":"Open"},"description":{"type":"doc","version":1,"content":[{"type":"unknown","attrs":{"value":"preserve"}}]}}}`

func fixture(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	c, err := New(Config{site + "/", "fixture@example.test", "fixture-token"})
	if err != nil {
		t.Fatal(err)
	}
	tr := c.http.Transport.(*http.Transport)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	// The fixture certificate is for example.com, not our synthetic tenant.
	// Trust only the fixture root and route only the expected authority to loopback.
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, ServerName: "example.com"}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "fixture.atlassian.net:443" {
			t.Errorf("unexpected dial authority: %s", addr)
			return nil, errors.New("unexpected fixture dial")
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	return c, server
}

func TestReadAndSearchContract(t *testing.T) {
	const jql = `project = NEW AND summary ~ "a+b & c"`
	const token = `+/= &`
	var calls atomic.Int32
	c, _ := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		email, password, ok := r.BasicAuth()
		q := r.URL.Query()
		if r.Method != "GET" || r.Host != "fixture.atlassian.net" || !ok ||
			email != "fixture@example.test" || password != "fixture-token" ||
			r.Header.Get("Accept") != "application/json" || q.Get("fields") != issueFields {
			t.Error("wrong GET contract")
		}
		switch r.URL.Path {
		case "/rest/api/3/issue/10001", "/rest/api/3/issue/OLD-7":
			io.WriteString(w, sample)
		case "/rest/api/3/search/jql":
			if q.Get("jql") != jql || q.Get("maxResults") != "1" {
				t.Error("wrong search parameters")
			}
			switch q.Get("nextPageToken") {
			case "":
				fmt.Fprintf(w, `{"issues":[%s],"isLast":false,"nextPageToken":%q}`, sample, token)
			case token:
				io.WriteString(w, `{"issues":[],"isLast":true}`)
			default:
				t.Error("wrong token")
			}
		default:
			t.Error("wrong route")
		}
	})
	ctx := context.Background()
	for _, ref := range []string{"10001", "OLD-7"} {
		i, err := c.Read(ctx, ref)
		if err != nil || i.SourceID != "10001" || i.Key != "NEW-7" || i.URL != site+"/browse/NEW-7" ||
			i.SiteURL != site || i.Title == nil || *i.Title != "Title" || i.Status == nil || *i.Status != "Open" ||
			i.ProjectID == nil || *i.ProjectID != "101" || i.ProjectKey == nil || *i.ProjectKey != "NEW" ||
			i.UpdatedAt == nil || i.UpdatedAt.Format(time.RFC3339Nano) != "2026-01-02T01:04:05.123Z" ||
			i.Description.State != DescriptionADF || !strings.Contains(string(i.Description.Raw), `"value":"preserve"`) {
			t.Fatalf("issue = %+v, %v", i, err)
		}
	}
	p, err := c.Search(ctx, SearchQuery{JQL: jql, Limit: 1})
	if err != nil || len(p.Issues) != 1 || p.NextPageToken != token || calls.Load() != 3 {
		t.Fatalf("first page = %+v, %v", p, err)
	}
	p, err = c.Search(ctx, SearchQuery{JQL: jql, Limit: 1, NextPageToken: p.NextPageToken})
	if err != nil || len(p.Issues) != 0 || p.NextPageToken != "" || calls.Load() != 4 {
		t.Fatalf("last page = %+v, %v", p, err)
	}
}

func checkError(t *testing.T, err error, kind ErrorKind, status int) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Kind != kind || e.StatusCode != status {
		t.Fatalf("error = %v, want %s (%d)", err, kind, status)
	}
	for _, secret := range []string{"private body", "private query", "fixture-token", "atlassian.net"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked %q", secret)
		}
	}
	return e
}

func TestRejectedInputsWithoutNetwork(t *testing.T) {
	for _, origin := range []string{"http://fixture.atlassian.net", "https://atlassian.net",
		site + ".evil.test", site + ":443", site + "/path", site + "?", site + "#",
		"https://user:pass@fixture.atlassian.net", "https://127.0.0.1", "https://other.fixture.atlassian.net"} {
		_, err := New(Config{origin, "user", "token"})
		checkError(t, err, InvalidInput, 0)
	}
	_, err := New(Config{SiteURL: site})
	checkError(t, err, InvalidInput, 0)
	c, _ := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	_, err = c.Read(context.Background(), "../search")
	checkError(t, err, InvalidInput, 0)
	for _, q := range []SearchQuery{{JQL: " "}, {JQL: "x", Limit: 51}, {JQL: "x", Limit: -1},
		{JQL: strings.Repeat("x", 4097)}, {JQL: "x", NextPageToken: strings.Repeat("x", maxToken+1)}} {
		_, err := c.Search(context.Background(), q)
		checkError(t, err, InvalidInput, 0)
	}
}

func TestHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		kind   ErrorKind
	}{
		{302, UnexpectedStatus}, {400, UnexpectedStatus}, {401, Forbidden}, {403, Forbidden},
		{404, NotFound}, {429, RateLimited}, {503, Unavailable},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			var calls atomic.Int32
			c, _ := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", "/redirect-target")
				w.Header().Set("Retry-After", "12")
				w.WriteHeader(tc.status)
				io.WriteString(w, "private body")
			})
			_, err := c.Search(context.Background(), SearchQuery{JQL: "private query"})
			e := checkError(t, err, tc.kind, tc.status)
			if calls.Load() != 1 || (tc.status == 429 && e.RetryAfter != 12*time.Second) {
				t.Fatalf("calls = %d, retry-after = %v", calls.Load(), e.RetryAfter)
			}
		})
	}
}

func TestOfflineAndBodyDeadline(t *testing.T) {
	c, server := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	c.http.Timeout = 100 * time.Millisecond
	_, err := c.Read(context.Background(), "1")
	checkError(t, err, Unavailable, 0)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("missing deadline sentinel: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = c.Read(ctx, "1")
	checkError(t, err, Unavailable, 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("missing cancellation sentinel: %v", err)
	}
	server.Close()
	_, err = c.Read(context.Background(), "1")
	checkError(t, err, Unavailable, 0)
}

func TestInvalidResponses(t *testing.T) {
	for _, tc := range []struct {
		body   string
		search bool
		kind   ErrorKind
	}{
		{strings.Repeat(" ", maxBody+1), false, ResponseTooLarge},
		{sample + `{}`, false, InvalidResponse},
		{`{"id":"10001","key":"NEW-7"}`, false, InvalidResponse},
		{strings.Replace(sample, "10001", "10002", 1), false, InvalidResponse},
		{`{"issues":[],"isLast":false}`, true, InvalidResponse},
		{`{"issues":[],"nextPageToken":"current"}`, true, InvalidResponse},
		{`{"issues":null}`, true, InvalidResponse},
		{`{"issues":[` + sample + `,` + sample + `]}`, true, InvalidResponse},
	} {
		c, _ := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			io.WriteString(w, tc.body)
		})
		var err error
		if tc.search {
			_, err = c.Search(context.Background(), SearchQuery{JQL: "x", Limit: 1, NextPageToken: "current"})
		} else {
			_, err = c.Read(context.Background(), "10001")
		}
		checkError(t, err, tc.kind, 0)
	}
}

func TestMissingNullAndUnsupportedDescription(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		state DescriptionState
	}{
		{"", DescriptionUnavailable}, {"null", DescriptionNull},
		{`"unrendered"`, DescriptionUnsupported}, {`{"type":"doc","version":2}`, DescriptionUnsupported},
		{`{"type":"doc","version":1,"content":[]}`, DescriptionADF},
	} {
		c, _ := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			fields := ""
			if tc.raw != "" {
				fields = `"description":` + tc.raw
			}
			fmt.Fprintf(w, `{"id":"1","key":"TEST-1","fields":{%s}}`, fields)
		})
		i, err := c.Read(context.Background(), "1")
		if err != nil || i.Description.State != tc.state || string(i.Description.Raw) != tc.raw ||
			i.Title != nil || i.ProjectKey != nil || i.ProjectID != nil || i.Status != nil || i.UpdatedAt != nil {
			t.Fatalf("issue = %+v, %v", i, err)
		}
	}
}
