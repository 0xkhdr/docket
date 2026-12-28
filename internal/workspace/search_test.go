package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSearchCurrentLiteralContent(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	for _, doc := range []struct {
		kind string
		base int
		body string
	}{
		{"note", 0, "old revision"},
		{"note", 1, "See DOCUMENTS [100%]"},
		{"spec", 0, "# Documents [100%]"},
	} {
		if _, err := s.SaveDocument(ctx, id, doc.kind, doc.base, doc.body); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		query string
		kinds []string
	}{
		{"  dOcUmEnTs  ", []string{"", "note", "spec"}},
		{"[100%]", []string{"note", "spec"}},
		{"old revision", nil},
		{id, nil},
		{"note", nil},
		{"documents OR revision", nil},
	} {
		got, err := s.Search(ctx, tc.query)
		if err != nil {
			t.Fatal(err)
		}
		want := make([]SearchResult, 0, len(tc.kinds))
		for _, kind := range tc.kinds {
			want = append(want, SearchResult{DocketID: id, Title: "Documents", Kind: kind})
		}
		if got == nil || !slices.Equal(got, want) {
			t.Fatalf("Search(%q) = %#v, want %#v", tc.query, got, want)
		}
	}
}

func TestSearchRejectsUnverifiedBody(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	if _, err := s.SaveDocument(ctx, id, "note", 0, "original body"); err != nil {
		t.Fatal(err)
	}
	var rel string
	if err := s.db.QueryRowContext(ctx, "SELECT path FROM document_revisions").Scan(&rel); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, rel)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("Documents"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Search(ctx, "Documents"); got != nil || !errors.Is(err, ErrIntegrity) {
		t.Fatalf("search with corrupt current body = %#v, %v", got, err)
	}
}

func TestSearchLimitsAndJSON(t *testing.T) {
	_, s, id := documentFixture(t)
	ctx := t.Context()
	for _, query := range []string{"", " \t\n", "\xff", strings.Repeat("é", MaxSearchQueryBytes/2+1), strings.Repeat(" ", MaxSearchQueryBytes) + "x"} {
		if _, err := s.Search(ctx, query); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid query of %d bytes: %v", len(query), err)
		}
	}
	if _, err := s.Search(ctx, strings.Repeat("x", MaxSearchQueryBytes)); err != nil {
		t.Fatalf("query at byte limit: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Search(cancelled, "Documents"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled search: %v", err)
	}

	first, err := s.Show(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{id}
	for range MaxSearchResults + 1 {
		d, err := s.Create(ctx, first.ProjectID, first.Title)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	slices.Sort(ids)
	got, err := s.Search(ctx, "Documents")
	if err != nil || len(got) != MaxSearchResults {
		t.Fatalf("capped search returned %d results, error %v", len(got), err)
	}
	for i, result := range got {
		if result.DocketID != ids[i] || result.Kind != "" {
			t.Fatalf("result %d = %#v, want title hit for %q", i, result, ids[i])
		}
	}
	for _, tc := range []struct {
		kind string
		want string
	}{
		{"", `{"docket_id":"id","title":"title"}`},
		{"spec", `{"docket_id":"id","title":"title","kind":"spec"}`},
	} {
		b, err := json.Marshal(SearchResult{DocketID: "id", Title: "title", Kind: tc.kind})
		if err != nil || string(b) != tc.want {
			t.Fatalf("JSON = %s, %v; want %s", b, err, tc.want)
		}
	}
}
