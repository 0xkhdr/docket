package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/0xkhdr/docket/internal/jira"
)

const schemaV6 = `
CREATE TABLE jira_links (
  task_id TEXT PRIMARY KEY REFERENCES records(id),
  project_id TEXT NOT NULL REFERENCES records(id),
  site TEXT NOT NULL,
  source_id TEXT NOT NULL,
  last_checked TEXT NOT NULL,
  stale INTEGER NOT NULL CHECK(stale IN (0,1)),
  UNIQUE(project_id,site,source_id)
) STRICT;
CREATE TABLE jira_snapshots (
  task_id TEXT NOT NULL REFERENCES jira_links(task_id),
  revision INTEGER NOT NULL,
  issue TEXT NOT NULL CHECK(json_valid(issue)),
  PRIMARY KEY(task_id,revision)
) STRICT;
PRAGMA user_version=6;
`

type JiraReader interface {
	Read(context.Context, string) (jira.Issue, error)
}

type JiraSource struct {
	TaskID      string     `json:"task_id"`
	Revision    int        `json:"revision"`
	LastChecked string     `json:"last_checked"`
	Stale       bool       `json:"stale"`
	Issue       jira.Issue `json:"issue"`
}

func readJira(ctx context.Context, q queryer, task string) (JiraSource, error) {
	out := JiraSource{TaskID: task}
	var data []byte
	err := q.QueryRowContext(ctx, `SELECT l.last_checked,l.stale,s.revision,s.issue
		FROM jira_links l JOIN jira_snapshots s ON s.task_id=l.task_id
		WHERE l.task_id=? ORDER BY s.revision DESC LIMIT 1`, task).
		Scan(&out.LastChecked, &out.Stale, &out.Revision, &data)
	if err == nil {
		err = json.Unmarshal(data, &out.Issue)
	}
	return out, classify(err)
}

func (s *Store) ReadJira(ctx context.Context, task string) (JiraSource, error) {
	if err := s.checkIdentity(); err != nil {
		return JiraSource{}, err
	}
	return readJira(ctx, s.db, task)
}

// ImportJira deduplicates by project, tenant, and stable issue ID. Remote
// metadata never overwrites an existing local title or document.
func (s *Store) ImportJira(ctx context.Context, project, ref string, reader JiraReader) (JiraSource, error) {
	if _, err := s.ReadProject(ctx, project); err != nil {
		return JiraSource{}, err
	}
	start := jiraCheckTime()
	issue, err := reader.Read(ctx, ref)
	if err != nil {
		return JiraSource{}, err
	}
	var result JiraSource
	err = s.write(ctx, func(c *sql.Conn) error {
		var task string
		err := c.QueryRowContext(ctx, `SELECT task_id FROM jira_links
			WHERE project_id=? AND site=? AND source_id=?`, project, issue.SiteURL, issue.SourceID).Scan(&task)
		if errors.Is(err, sql.ErrNoRows) {
			task = newID()
			name := issue.Key
			if issue.Title != nil && strings.TrimSpace(*issue.Title) != "" {
				name = *issue.Title
			}
			if _, err := c.ExecContext(ctx, "INSERT INTO records(id,type,name,project_id) VALUES(?,'docket',?,?)", task, name, project); err != nil {
				return err
			}
			if err := audit(ctx, c, "create", task, nil, nil); err != nil {
				return err
			}
			if _, err := c.ExecContext(ctx, "INSERT INTO jira_links VALUES(?,?,?,?,?,0)", task, project, issue.SiteURL, issue.SourceID, start); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := saveJira(ctx, c, task, start, issue); err != nil {
			return err
		}
		result, err = readJira(ctx, c, task)
		return err
	})
	return result, err
}

func (s *Store) RefreshJira(ctx context.Context, task, site string, reader JiraReader) (JiraSource, error) {
	current, err := s.ReadJira(ctx, task)
	if err != nil {
		return JiraSource{}, err
	}
	if strings.TrimSuffix(site, "/") != current.Issue.SiteURL {
		return JiraSource{}, ErrInvalid
	}
	start := jiraCheckTime()
	issue, err := reader.Read(ctx, current.Issue.SourceID)
	if err != nil {
		if ctx.Err() != nil {
			return JiraSource{}, err
		}
		markErr := s.write(ctx, func(c *sql.Conn) error {
			_, e := c.ExecContext(ctx, "UPDATE jira_links SET stale=1,last_checked=? WHERE task_id=? AND last_checked<=?", start, task, start)
			return e
		})
		return JiraSource{}, errors.Join(err, markErr)
	}
	if issue.SiteURL != current.Issue.SiteURL || issue.SourceID != current.Issue.SourceID {
		return JiraSource{}, ErrInvalid
	}
	err = s.write(ctx, func(c *sql.Conn) error { return saveJira(ctx, c, task, start, issue) })
	if err != nil {
		return JiraSource{}, err
	}
	return s.ReadJira(ctx, task)
}

func jiraCheckTime() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z") }

func saveJira(ctx context.Context, c *sql.Conn, task, checked string, issue jira.Issue) error {
	next, err := json.Marshal(issue)
	if err != nil {
		return err
	}
	prior, err := readJira(ctx, c, task)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if prior.LastChecked > checked {
		return nil
	}
	old, err := json.Marshal(prior.Issue)
	if err != nil {
		return err
	}
	if prior.Revision == 0 || !bytes.Equal(next, old) {
		if _, err := c.ExecContext(ctx, "INSERT INTO jira_snapshots VALUES(?,?,?)", task, prior.Revision+1, string(next)); err != nil {
			return err
		}
	}
	_, err = c.ExecContext(ctx, "UPDATE jira_links SET last_checked=?,stale=0 WHERE task_id=?", checked, task)
	return err
}
