package workspace

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

const MaxDocumentBytes = 4 << 20
const (
	Note = "note"
	Spec = "spec"
)

type Document struct {
	OwnerID  string `json:"owner_id"`
	Kind     string `json:"kind"`
	Revision int    `json:"revision"`
	Body     string `json:"body"`
}

type ConflictError struct{ Expected, Current int }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s: expected %d, current %d", ErrConflict, e.Expected, e.Current)
}
func (e *ConflictError) Unwrap() error { return ErrConflict }

type revision struct {
	owner, kind, file, digest string
	number                    int
}

func newID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func validID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 16 && hex.EncodeToString(b) == id
}
func validDocumentKind(kind string) bool { return kind == Note || kind == Spec }
func validKind(kind string) bool         { return validDocumentKind(kind) || validReportKind(kind) }
func (r revision) base() string {
	return fmt.Sprintf("documents/%s/%s/r%06d-", r.owner, r.kind, r.number)
}

func (r revision) read(root *os.Root) (string, error) {
	attempt, ok := strings.CutPrefix(path.Dir(r.file), r.base())
	if !ok || !validID(attempt) || !validID(r.owner) || !validKind(r.kind) || r.number < 1 ||
		r.file != r.base()+attempt+"/body.md" {
		return "", fmt.Errorf("%w: invalid revision path %q", ErrIntegrity, r.file)
	}
	if err := documentDir(root, path.Dir(r.file), false); err != nil {
		return "", fmt.Errorf("%w: %v", ErrIntegrity, err)
	}
	info, err := root.Lstat(r.file)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: cannot read regular revision %q: %v", ErrIntegrity, r.file, err)
	}
	f, err := root.Open(r.file)
	if err != nil {
		return "", fmt.Errorf("%w: open %q: %v", ErrIntegrity, r.file, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxDocumentBytes+1))
	if err != nil || len(b) > MaxDocumentBytes || !utf8.Valid(b) || fmt.Sprintf("%x", sha256.Sum256(b)) != r.digest {
		return "", fmt.Errorf("%w: unreadable or changed revision %q: %v", ErrIntegrity, r.file, err)
	}
	return string(b), nil
}

// ReadDocument reads the current revision. Project and Docket IDs share one
// namespace; each owner can have one note and one spec.
func (s *Store) ReadDocument(ctx context.Context, owner, kind string) (Document, error) {
	return s.ReadRevision(ctx, owner, kind, 0)
}

// ReadRevision reads a historical revision, or the current revision when n=0.
func (s *Store) ReadRevision(ctx context.Context, owner, kind string, n int) (Document, error) {
	if !validDocumentKind(kind) {
		return Document{}, ErrInvalid
	}
	return s.readRevision(ctx, owner, kind, n)
}

func (s *Store) readRevision(ctx context.Context, owner, kind string, n int) (Document, error) {
	if !validKind(kind) || n < 0 {
		return Document{}, ErrInvalid
	}
	if err := s.checkIdentity(); err != nil {
		return Document{}, err
	}
	r, err := lookup(ctx, s.db, owner, kind, n)
	if check := s.checkIdentity(); check != nil {
		return Document{}, check
	}
	if err != nil {
		return Document{}, err
	}
	body, err := r.read(s.root)
	if err != nil {
		return Document{}, err
	}
	if err := s.checkIdentity(); err != nil {
		return Document{}, err
	}
	return Document{OwnerID: owner, Kind: kind, Revision: r.number, Body: body}, nil
}

func lookup(ctx context.Context, q queryer, owner, kind string, n int) (revision, error) {
	r := revision{owner: owner, kind: kind}
	err := q.QueryRowContext(ctx, `SELECT revision,path,digest FROM revisions
		WHERE owner_id=? AND kind=? AND (?=0 OR revision=?)
		ORDER BY revision DESC LIMIT 1`, owner, kind, n, n).Scan(&r.number, &r.file, &r.digest)
	return r, classify(err)
}

// SaveDocument appends an immutable revision. Use expected=0 for the first
// revision. On conflict reload before retrying; on any ambiguous I/O failure,
// reload and inspect Verify's recoverable paths before retrying.
func (s *Store) SaveDocument(ctx context.Context, owner, kind string, expected int, body string) (Document, error) {
	if !validDocumentKind(kind) {
		return Document{}, ErrInvalid
	}
	return s.saveRevision(ctx, owner, kind, expected, body, nil)
}

func (s *Store) saveRevision(ctx context.Context, owner, kind string, expected int, body string, metadata func(*sql.Conn, int) error) (Document, error) {
	return s.saveRevisionChecked(ctx, owner, kind, expected, body, nil, metadata)
}

func (s *Store) saveRevisionChecked(ctx context.Context, owner, kind string, expected int, body string, before func(*sql.Conn) (int, error), metadata func(*sql.Conn, int) error) (Document, error) {
	if !validKind(kind) || expected < 0 || len(body) > MaxDocumentBytes || !utf8.ValidString(body) {
		return Document{}, ErrInvalid
	}
	number := expected + 1
	err := s.write(ctx, func(c *sql.Conn) error {
		if before != nil {
			prior, err := before(c)
			if err != nil {
				return err
			}
			if prior != 0 {
				number = prior
				return nil
			}
		}
		var exists int
		if err := c.QueryRowContext(ctx, "SELECT 1 FROM records WHERE id=?", owner).Scan(&exists); err != nil {
			return err
		}
		if !validID(owner) {
			return fmt.Errorf("%w: malformed owner ID", ErrIntegrity)
		}
		current, err := lookup(ctx, c, owner, kind, 0)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if current.number != expected {
			return &ConflictError{Expected: expected, Current: current.number}
		}
		if current.number != 0 {
			if _, err := current.read(s.root); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.checkIdentity(); err != nil {
			return err
		}
		r := revision{owner: owner, kind: kind, number: expected + 1, digest: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
		if err := r.publish(s.root, body); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO revisions VALUES(?,?,?,?,?)", owner, kind, r.number, r.file, r.digest); err != nil {
			return err
		}
		if metadata != nil {
			if err := metadata(c, r.number); err != nil {
				return err
			}
		}
		return audit(ctx, c, "save", owner, kind, r.number)
	})
	if err != nil {
		return Document{}, err
	}
	return Document{OwnerID: owner, Kind: kind, Revision: number, Body: body}, nil
}

func (r *revision) publish(root *os.Root, body string) error {
	dir := r.base() + newID()
	if err := documentDir(root, path.Dir(dir), true); err != nil {
		return err
	}
	// Claim a new directory; neither retry nor rename can replace an earlier
	// attempt. Leave staged and published bytes alone on every failure.
	if err := root.Mkdir(dir, 0700); err != nil {
		return err
	}
	staged := dir + "/body.stage"
	if err := writeImmutable(root, staged, body); err != nil {
		return err
	}
	r.file = dir + "/body.md"
	if err := root.Rename(staged, r.file); err != nil {
		return err
	}
	return syncParents(root, dir)
}

// Reject redirected managed directories, even within the workspace. os.Root
// additionally confines operations if a component is renamed concurrently.
func documentDir(root *os.Root, name string, create bool) error {
	dir := "."
	for _, component := range strings.Split(name, "/") {
		dir = path.Join(dir, component)
		if create {
			if err := root.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
		}
		st, err := root.Lstat(dir)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return fmt.Errorf("%w: not a managed directory: %s", ErrIntegrity, dir)
		}
	}
	return nil
}

func writeImmutable(root *os.Root, file, body string) error {
	f, err := root.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func syncParents(root *os.Root, dir string) error {
	for {
		f, err := root.Open(dir)
		if err != nil {
			return err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
		if dir == "." {
			return nil
		}
		dir = path.Dir(dir)
	}
}
