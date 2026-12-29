package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (s *Store) Project(ctx context.Context, id string) (Project, error) {
	var p Project
	err := s.db.QueryRowContext(ctx, `SELECT id, path FROM projects WHERE id = ?`, id).Scan(&p.ID, &p.Path)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, fmt.Errorf("%w: project %q", ErrNotFound, id)
	}
	return p, err
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, path FROM projects ORDER BY path, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Path); err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

func (s *Store) ListDockets(ctx context.Context, projectID string) ([]Docket, error) {
	return s.listDockets(ctx, projectID, false)
}

func (s *Store) ListArchivedDockets(ctx context.Context, projectID string) ([]Docket, error) {
	return s.listDockets(ctx, projectID, true)
}

func (s *Store) listDockets(ctx context.Context, projectID string, archived bool) ([]Docket, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+docketColumns+` FROM dockets
WHERE project_id = ? AND archived = ? ORDER BY title, id`, projectID, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dockets := []Docket{}
	for rows.Next() {
		var d Docket
		if err := scanDocket(rows, &d); err != nil {
			return nil, err
		}
		dockets = append(dockets, d)
	}
	return dockets, rows.Err()
}
