package workspace

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxSearchQueryBytes = 512
	MaxSearchResults    = 100
)

type SearchResult struct {
	DocketID string `json:"docket_id"`
	Title    string `json:"title"`
	Kind     string `json:"kind,omitempty"`
}

// Search matches a trimmed, case-insensitive literal substring of the docket
// title or current note/spec Markdown. Results are ordered by docket ID, then
// title, note, spec, and capped at MaxSearchResults.
//
// The M1 fallback scans canonical content rather than maintaining an FTS index
// alongside document publication. Searches with few matches can scan the whole
// workspace; each body read is verified and bounded by MaxDocumentBytes.
func (s *Store) Search(ctx context.Context, query string) ([]SearchResult, error) {
	return s.search(ctx, query, false)
}

// SearchArchived matches only archived Dockets and their current documents.
func (s *Store) SearchArchived(ctx context.Context, query string) ([]SearchResult, error) {
	return s.search(ctx, query, true)
}

func (s *Store) search(ctx context.Context, query string, archived bool) ([]SearchResult, error) {
	if len(query) > MaxSearchQueryBytes || !utf8.ValidString(query) {
		return nil, fmt.Errorf("%w: search query must be UTF-8 and at most %d bytes", ErrInvalid, MaxSearchQueryBytes)
	}
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil, fmt.Errorf("%w: search query is required", ErrInvalid)
	}

	// Use one snapshot for both candidate enumeration and revision lookup,
	// without reserving the SQLite writer.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
SELECT id AS docket_id, title, '' AS kind FROM dockets
WHERE archived = ?1
UNION ALL
SELECT docket_id, title, kind FROM documents JOIN dockets ON dockets.id = documents.docket_id
WHERE archived = ?1 AND kind IN ('note', 'spec')
ORDER BY docket_id, kind`, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := make([]SearchResult, 0)
	for len(results) < MaxSearchResults && rows.Next() {
		var result SearchResult
		if err := rows.Scan(&result.DocketID, &result.Title, &result.Kind); err != nil {
			return nil, err
		}
		text := result.Title
		if result.Kind != "" {
			doc, err := s.readDocument(ctx, tx, result.DocketID, result.Kind)
			if err != nil {
				return nil, err
			}
			text = doc.Body
		}
		if strings.Contains(strings.ToLower(text), query) {
			results = append(results, result)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}
