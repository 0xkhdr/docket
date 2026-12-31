package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ProjectReader exposes only reads scoped to one project in an existing workspace.
type ProjectReader struct {
	store   *Store
	project string
}

// OpenProjectReader never creates or migrates a workspace. The SQLite handle
// reads live WAL data (not immutable mode); SQLite may use WAL sidecar files.
func OpenProjectReader(ctx context.Context, path, project string) (_ *ProjectReader, err error) {
	if path == "" || !validID(project) {
		return nil, ErrInvalid
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	s := &Store{root: root, path: path}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	if err := refuseSnapshot(root); err != nil {
		return nil, err
	}
	for _, name := range []string{databaseName, databaseName + "-wal", databaseName + "-shm", databaseName + "-journal"} {
		info, err := root.Lstat(name)
		if name != databaseName && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: not a regular file: %s", ErrIntegrity, name)
		}
	}
	s.dbInfo, err = root.Lstat(databaseName)
	if err != nil {
		return nil, err
	}
	s.db, err = openGuardedDB(filepath.Join(path, databaseName), "ro", s.checkIdentity)
	if err != nil {
		return nil, err
	}
	app, version, err := format(ctx, s.db)
	if err != nil {
		return nil, classify(err)
	}
	if app != applicationID || version != schemaVersion {
		return nil, fmt.Errorf("%w: application %x, schema %d", ErrFormat, app, version)
	}
	r := &ProjectReader{store: s, project: project}
	if _, err := r.ReadProject(ctx); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *ProjectReader) Close() error { return r.store.Close() }

func (r *ProjectReader) ReadProject(ctx context.Context) (Project, error) {
	return r.store.ReadProject(ctx, r.project)
}

// ReadDocket reads metadata and optionally the current note or spec. Missing
// documents on visible Dockets are represented by nil.
func (r *ProjectReader) ReadDocket(ctx context.Context, id, kind string) (Docket, *Document, error) {
	if !validID(id) || (kind != "" && !validDocumentKind(kind)) {
		return Docket{}, nil, ErrInvalid
	}
	if err := r.store.checkIdentity(); err != nil {
		return Docket{}, nil, err
	}
	var d Docket
	err := r.store.db.QueryRowContext(ctx, `SELECT id,project_id,name FROM records
		WHERE id=? AND type='docket' AND project_id=?`, id, r.project).Scan(&d.ID, &d.ProjectID, &d.Name)
	if err != nil || kind == "" {
		return d, nil, classify(err)
	}
	if err := ctx.Err(); err != nil {
		return Docket{}, nil, err
	}
	doc, err := r.store.ReadDocument(ctx, d.ID, kind)
	if errors.Is(err, ErrNotFound) {
		return d, nil, nil
	}
	if err != nil {
		return Docket{}, nil, err
	}
	return d, &doc, ctx.Err()
}
