package workspace

import (
	"context"
	"fmt"
	"strings"
)

type SearchHit struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Name      string   `json:"name"`
	ProjectID string   `json:"project_id,omitempty"`
	Matches   []string `json:"matches"`
}

// Search scans committed titles and current Markdown only. It does not index
// the filesystem or expose historical or uncommitted text as a current match.
func (s *Store) Search(ctx context.Context, text string) ([]SearchHit, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return nil, fmt.Errorf("%w: empty search", ErrInvalid)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.type,r.name,coalesce(r.project_id,''),
		coalesce(d.kind,''),coalesce(d.revision,0),coalesce(d.path,''),coalesce(d.digest,'')
		FROM records r LEFT JOIN revisions d ON d.owner_id=r.id AND d.revision=(
		  SELECT max(revision) FROM revisions WHERE owner_id=r.id AND kind=d.kind)
		ORDER BY r.id,d.kind`)
	if err != nil {
		return nil, classify(err)
	}
	defer rows.Close()
	out := []SearchHit{}
	for rows.Next() {
		var hit SearchHit
		var rev revision
		if err := rows.Scan(&hit.ID, &hit.Type, &hit.Name, &hit.ProjectID, &rev.kind, &rev.number, &rev.file, &rev.digest); err != nil {
			return nil, classify(err)
		}
		rev.owner = hit.ID
		if strings.Contains(strings.ToLower(hit.Name), text) {
			hit.Matches = append(hit.Matches, "name")
		}
		var match string
		if rev.number != 0 {
			body, err := rev.read(s.root)
			if err != nil {
				return nil, err
			}
			if strings.Contains(strings.ToLower(body), text) {
				match = rev.kind
			}
		}
		if len(out) > 0 && out[len(out)-1].ID == hit.ID {
			if match != "" {
				out[len(out)-1].Matches = append(out[len(out)-1].Matches, match)
			}
		} else {
			if match != "" {
				hit.Matches = append(hit.Matches, match)
			}
			if len(hit.Matches) > 0 {
				out = append(out, hit)
			}
		}
	}
	return out, classify(rows.Err())
}

func (s *Store) documents(ctx context.Context, q queryer, id string) ([]Document, error) {
	out := []Document{}
	for _, kind := range []string{Note, Spec} {
		r, err := lookup(ctx, q, id, kind, 0)
		if err == ErrNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		body, err := r.read(s.root)
		if err != nil {
			return nil, err
		}
		out = append(out, Document{OwnerID: id, Kind: kind, Revision: r.number, Body: body})
	}
	return out, nil
}
