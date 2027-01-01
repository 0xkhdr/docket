package workspace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
)

const schemaV5 = `
CREATE TABLE note_contributions (
  project_id TEXT NOT NULL REFERENCES records(id),
  actor TEXT NOT NULL,
  request_id TEXT NOT NULL,
  owner_id TEXT NOT NULL,
  kind TEXT GENERATED ALWAYS AS ('note') VIRTUAL,
  revision INTEGER NOT NULL,
  expected INTEGER NOT NULL,
  digest TEXT NOT NULL,
  recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY(project_id,actor,request_id),
  FOREIGN KEY(owner_id,kind,revision) REFERENCES revisions(owner_id,kind,revision)
) STRICT;
PRAGMA user_version=5;
`

var (
	contributionLabel = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	ErrRequestReuse   = errors.New("request ID already used for a different contribution")
)

// ContributeNote is the only agent write. The launch-selected project and
// actor are supplied by the transport, never by the tool caller.
func (s *Store) ContributeNote(ctx context.Context, project, actor, request, owner string, expected int, body string) (int, error) {
	if !validID(project) || !validID(owner) || !contributionLabel.MatchString(actor) || !contributionLabel.MatchString(request) || len(body) > 8<<10 {
		return 0, ErrInvalid
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	doc, err := s.saveRevisionChecked(ctx, owner, Note, expected, body, func(c *sql.Conn) (int, error) {
		var visible int
		err := c.QueryRowContext(ctx, "SELECT 1 FROM records WHERE id=? AND project_id=? AND type='docket'", owner, project).Scan(&visible)
		if err != nil {
			return 0, classify(err)
		}
		var priorOwner, priorDigest string
		var priorExpected, priorRevision int
		err = c.QueryRowContext(ctx, `SELECT owner_id,expected,digest,revision FROM note_contributions
			WHERE project_id=? AND actor=? AND request_id=?`, project, actor, request).
			Scan(&priorOwner, &priorExpected, &priorDigest, &priorRevision)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		if priorOwner != owner || priorExpected != expected || priorDigest != digest {
			return 0, ErrRequestReuse
		}
		return priorRevision, nil
	}, func(c *sql.Conn, revision int) error {
		_, err := c.ExecContext(ctx, `INSERT INTO note_contributions
			(project_id,actor,request_id,owner_id,revision,expected,digest) VALUES(?,?,?,?,?,?,?)`,
			project, actor, request, owner, revision, expected, digest)
		return err
	})
	return doc.Revision, err
}
