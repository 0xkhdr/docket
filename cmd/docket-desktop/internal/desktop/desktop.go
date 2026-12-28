package desktop

import (
	"context"
	"errors"

	"github.com/0xkhdr/docket/internal/workspace"
)

// Desktop exposes only the workspace operations used by the embedded UI.
type Desktop struct {
	store *workspace.Store
	path  string
}

func New(store *workspace.Store, path string) *Desktop {
	return &Desktop{store: store, path: path}
}

func (d *Desktop) WorkspacePath() string {
	return d.path
}

func (d *Desktop) ListProjects(ctx context.Context) ([]workspace.Project, error) {
	return d.store.ListProjects(ctx)
}

func (d *Desktop) AddProject(ctx context.Context, path string) (workspace.Project, error) {
	return d.store.AddProject(ctx, path)
}

func (d *Desktop) ListDockets(ctx context.Context, projectID string) ([]workspace.Docket, error) {
	return d.store.ListDockets(ctx, projectID)
}

func (d *Desktop) CreateDocket(ctx context.Context, projectID, title string) (workspace.Docket, error) {
	return d.store.Create(ctx, projectID, title)
}

func (d *Desktop) ReadDocument(ctx context.Context, docketID, kind string) (workspace.Document, error) {
	doc, err := d.store.ReadDocument(ctx, docketID, kind)
	if errors.Is(err, workspace.ErrNotFound) {
		// Only offer a new document (expected revision 0) on an existing docket.
		if _, err := d.store.Show(ctx, docketID); err != nil {
			return workspace.Document{}, err
		}
		return workspace.Document{DocketID: docketID, Kind: kind}, nil
	}
	return doc, err
}

func (d *Desktop) SaveDocument(ctx context.Context, docketID, kind string, expected int, body string) (workspace.Document, error) {
	return d.store.SaveDocument(ctx, docketID, kind, expected, body)
}

func (d *Desktop) Search(ctx context.Context, query string) ([]workspace.SearchResult, error) {
	return d.store.Search(ctx, query)
}
