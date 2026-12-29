package workspace

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const MaxDocumentBytes = 1 << 20

var (
	ErrConflict  = errors.New("document revision conflict")
	ErrIntegrity = errors.New("document integrity failure")
)

type Document struct {
	DocketID string `json:"docket_id"`
	Kind     string `json:"kind"`
	Revision int    `json:"revision"`
	Body     string `json:"body"`
}

func validateDocumentKey(docketID, kind string) error {
	if docketID == "" || (kind != "note" && kind != "spec") {
		return fmt.Errorf("%w: docket ID and document kind (note or spec) are required", ErrInvalid)
	}
	return nil
}

// managedDocumentKey also recognizes record-owned Markdown. Public document
// operations deliberately retain the narrower note/spec boundary.
func managedDocumentKey(docketID, kind string) bool {
	return validateDocumentKey(docketID, kind) == nil || docketID != "" && validRecordDocumentKind(kind)
}

// SaveDocument creates a revision when expected matches the current revision.
// Pass zero to create a document that does not yet exist.
func (s *Store) SaveDocument(ctx context.Context, docketID, kind string, expected int, body string) (Document, error) {
	if err := validateDocumentKey(docketID, kind); err != nil {
		return Document{}, err
	}
	if expected < 0 || len(body) > MaxDocumentBytes || !utf8.ValidString(body) {
		return Document{}, fmt.Errorf("%w: expected revision must be nonnegative and body must be UTF-8 up to %d bytes", ErrInvalid, MaxDocumentBytes)
	}
	d := Document{DocketID: docketID, Kind: kind, Body: body}
	// BEGIN IMMEDIATE serializes publication with other processes using this
	// workspace, including recovery inspection and migrations.
	err := s.write(ctx, "document."+kind+".save", &docketID, func(tx *sql.Tx) (bool, error) {
		return true, s.saveDocumentRevision(ctx, tx, &d, expected)
	})
	if err != nil {
		return Document{}, err
	}
	return d, nil
}

func (s *Store) saveDocumentRevision(ctx context.Context, tx *sql.Tx, d *Document, expected int) error {
	var current int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(documents.revision, 0)
FROM dockets LEFT JOIN documents ON documents.docket_id = dockets.id AND documents.kind = ?
WHERE dockets.id = ?`, d.Kind, d.DocketID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: docket %q", ErrNotFound, d.DocketID)
	}
	if err != nil {
		return err
	}
	if current != expected {
		return fmt.Errorf("%w: expected %d, current %d", ErrConflict, expected, current)
	}
	if current > 0 {
		if _, err := s.readDocument(ctx, tx, d.DocketID, d.Kind); err != nil {
			return err
		}
	}
	d.Revision = current + 1
	return s.commitDocumentRevision(ctx, tx, *d)
}

func (s *Store) commitDocumentRevision(ctx context.Context, tx *sql.Tx, d Document) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.publishDocument(d)
	if err != nil {
		return fmt.Errorf("publish document: %w", err)
	}
	hash := sha256.Sum256([]byte(d.Body))
	if _, err := tx.ExecContext(ctx, `INSERT INTO document_revisions
(docket_id, kind, revision, path, sha256) VALUES (?, ?, ?, ?, ?)`,
		d.DocketID, d.Kind, d.Revision, path, hash[:]); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO documents (docket_id, kind, revision) VALUES (?, ?, ?)
ON CONFLICT (docket_id, kind) DO UPDATE SET revision = excluded.revision`, d.DocketID, d.Kind, d.Revision)
	return err
}

const stagedMarkdown = "staged.md"
const publishedMarkdown = "body.md"

func (s *Store) publishDocument(d Document) (string, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return "", err
	}
	defer root.Close()

	// A reserved attempt directory prevents even an interrupted save of the
	// same logical revision from being overwritten. Its paths identify staged
	// and published bytes without a separately mutable recovery manifest.
	key := sha256.Sum256([]byte(d.DocketID))
	parent := filepath.Join("documents", "dockets", fmt.Sprintf("%x", key), d.Kind)
	if err := root.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	dir, err := reserveDocumentAttempt(root, parent, d.Revision)
	if err != nil {
		return "", err
	}
	stage, final := filepath.Join(dir, stagedMarkdown), filepath.Join(dir, publishedMarkdown)
	f, err := root.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
	if err != nil {
		return "", err
	}
	_, writeErr := io.WriteString(f, d.Body)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return "", err
	}
	if err := root.Rename(stage, final); err != nil {
		return "", err
	}
	// Flush the rename and every directory entry that might be newly created.
	for p := dir; ; p = filepath.Dir(p) {
		f, err := root.Open(p)
		if err != nil {
			return "", err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return "", err
		}
		if p == "." {
			break
		}
	}
	return filepath.ToSlash(final), nil
}

func reserveDocumentAttempt(root *os.Root, parent string, revision int) (string, error) {
	// os.MkdirTemp takes an ambient path; reserve the name through the root.
	for range 10 {
		dir := filepath.Join(parent, fmt.Sprintf("r%06d-%s", revision, rand.Text()))
		err := root.Mkdir(dir, 0700)
		if !errors.Is(err, fs.ErrExist) {
			return dir, err
		}
	}
	return "", fmt.Errorf("reserve revision %d attempt in %q: %w", revision, parent, fs.ErrExist)
}

func (s *Store) ReadDocument(ctx context.Context, docketID, kind string) (Document, error) {
	if err := validateDocumentKey(docketID, kind); err != nil {
		return Document{}, err
	}
	return s.readDocument(ctx, s.db, docketID, kind)
}

type documentQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) readDocument(ctx context.Context, q documentQuerier, docketID, kind string) (Document, error) {
	d := Document{DocketID: docketID, Kind: kind}
	var path string
	var hash []byte
	err := q.QueryRowContext(ctx, `SELECT documents.revision, document_revisions.path, document_revisions.sha256
FROM documents LEFT JOIN document_revisions USING (docket_id, kind, revision)
WHERE documents.docket_id = ? AND documents.kind = ?`, docketID, kind).Scan(&d.Revision, &path, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, fmt.Errorf("%w: %s for docket %q", ErrNotFound, kind, docketID)
	}
	if err != nil {
		return Document{}, err
	}
	d.Body, err = s.readRevisionBody(path, hash)
	return d, err
}

func (s *Store) readRevisionBody(path string, hash []byte) (string, error) {
	local, err := filepath.Localize(path)
	if err != nil {
		return "", fmt.Errorf("%w: invalid revision path %q", ErrIntegrity, path)
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return "", fmt.Errorf("%w: open workspace root: %w", ErrIntegrity, err)
	}
	defer root.Close()

	// Reject non-regular entries before opening (a FIFO, for example, can
	// block on open), and verify the opened handle before reading.
	info, err := root.Lstat(local)
	if err != nil {
		return "", fmt.Errorf("%w: inspect %q: %w", ErrIntegrity, path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: revision %q is not a regular file", ErrIntegrity, path)
	}
	f, err := root.Open(local)
	if err != nil {
		return "", fmt.Errorf("%w: open %q: %w", ErrIntegrity, path, err)
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return "", fmt.Errorf("%w: stat opened revision %q: %w", ErrIntegrity, path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: opened revision %q is not a regular file", ErrIntegrity, path)
	}
	body, err := io.ReadAll(io.LimitReader(f, MaxDocumentBytes+1))
	if err != nil {
		return "", fmt.Errorf("%w: read %q: %w", ErrIntegrity, path, err)
	}
	actual := sha256.Sum256(body)
	if len(body) > MaxDocumentBytes || !utf8.Valid(body) || !bytes.Equal(hash, actual[:]) {
		return "", fmt.Errorf("%w: invalid or changed Markdown at %q", ErrIntegrity, path)
	}
	return string(body), nil
}

// RecoverableDocumentPaths reports workspace-relative Markdown paths from
// interrupted saves. A staged file may contain only part of the attempted body.
// Inspection never promotes or deletes these bytes.
func (s *Store) RecoverableDocumentPaths(ctx context.Context) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var paths []string
	base := filepath.Join(s.root, "documents", "dockets")
	err = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == base && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() || (entry.Name() != publishedMarkdown && entry.Name() != stagedMarkdown) {
			return nil
		}
		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		var committed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM document_revisions WHERE path = ?)`,
			rel).Scan(&committed); err != nil {
			return err
		}
		if !committed {
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return paths, tx.Commit()
}
