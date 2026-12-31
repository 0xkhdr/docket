package workspace

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Keep task progress and manual claims separate. Neither plan state nor task
// lifecycle is a verification result. Existing Stage 1 dockets start active.
const schemaV2 = `
CREATE TABLE task_state (
  task_id TEXT PRIMARY KEY,
  task_type TEXT GENERATED ALWAYS AS ('docket') VIRTUAL,
  state TEXT NOT NULL CHECK(state IN ('complete','archived')),
  FOREIGN KEY(task_id,task_type) REFERENCES records(id,type)
) STRICT;
CREATE TABLE task_items (
  id TEXT PRIMARY KEY,
  task_id TEXT NOT NULL,
  task_type TEXT GENERATED ALWAYS AS ('docket') VIRTUAL,
  kind TEXT NOT NULL CHECK(kind IN ('requirement','plan')),
  description TEXT NOT NULL,
  done INTEGER NOT NULL DEFAULT 0 CHECK(done IN (0,1) AND (done=0 OR kind='plan')),
  FOREIGN KEY(task_id,task_type) REFERENCES records(id,type)
) STRICT;
CREATE INDEX task_items_owner ON task_items(task_id,kind);
CREATE TABLE manual_evidence (
  id TEXT PRIMARY KEY,
  task_id TEXT NOT NULL,
  task_type TEXT GENERATED ALWAYS AS ('docket') VIRTUAL,
  source TEXT NOT NULL CHECK(length(trim(source))>0),
  description TEXT NOT NULL,
  reference TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK(outcome IN ('passed','failed','not-run','unknown')),
  recorded_at TEXT NOT NULL,
  FOREIGN KEY(task_id,task_type) REFERENCES records(id,type)
) STRICT;
CREATE INDEX manual_evidence_owner ON manual_evidence(task_id);
PRAGMA user_version=2;
`

type Task struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	State     string `json:"state"`
}

type Item struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Done        bool   `json:"done"`
}

type ManualEvidence struct {
	ID          string    `json:"id"`
	Source      string    `json:"source"`
	Description string    `json:"description"`
	Reference   string    `json:"reference"`
	Outcome     string    `json:"outcome"`
	RecordedAt  time.Time `json:"recorded_at"`
}

type TaskContext struct {
	Task         Task             `json:"task"`
	Documents    []Document       `json:"documents"`
	Requirements []Item           `json:"requirements"`
	Plan         []Item           `json:"plan"`
	Evidence     []ManualEvidence `json:"manual_evidence"`
}

var ErrState = fmt.Errorf("invalid task transition")

func collect[T any](ctx context.Context, q queryer, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, classify(err)
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, classify(err)
		}
		out = append(out, item)
	}
	return out, classify(rows.Err())
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	return collect(ctx, s.db, func(r *sql.Rows) (p Project, err error) {
		err = r.Scan(&p.ID, &p.Name)
		return
	}, `SELECT id,name FROM records WHERE type='project' ORDER BY rowid`)
}

const taskSelect = `SELECT r.id,r.project_id,r.name,coalesce(t.state,'active')
	FROM records r LEFT JOIN task_state t ON r.id=t.task_id WHERE r.type='docket'`

func findTask(ctx context.Context, q queryer, id string) (Task, error) {
	var t Task
	err := q.QueryRowContext(ctx, taskSelect+` AND r.id=?`, id).Scan(&t.ID, &t.ProjectID, &t.Name, &t.State)
	return t, classify(err)
}

func (s *Store) ReadTask(ctx context.Context, id string) (Task, error) {
	return findTask(ctx, s.db, id)
}

func (s *Store) ListTasks(ctx context.Context, project string, includeArchived bool) ([]Task, error) {
	if project != "" {
		if _, err := s.ReadProject(ctx, project); err != nil {
			return nil, err
		}
	}
	return collect(ctx, s.db, func(r *sql.Rows) (t Task, err error) {
		err = r.Scan(&t.ID, &t.ProjectID, &t.Name, &t.State)
		return
	}, taskSelect+` AND (?='' OR r.project_id=?) AND (? OR t.state IS NOT 'archived') ORDER BY r.rowid`, project, project, includeArchived)
}

func (s *Store) TransitionTask(ctx context.Context, id, next string) (Task, error) {
	var t Task
	err := s.write(ctx, func(c *sql.Conn) error {
		var err error
		t, err = findTask(ctx, c, id)
		if err != nil {
			return err
		}
		if !((t.State == "active" && next == "complete") || (t.State == "complete" && next == "archived")) {
			return fmt.Errorf("%w: %s to %s", ErrState, t.State, next)
		}
		_, err = c.ExecContext(ctx, `INSERT INTO task_state(task_id,state) VALUES(?,?)
			ON CONFLICT(task_id) DO UPDATE SET state=excluded.state`, id, next)
		t.State = next
		return err
	})
	return t, err
}

func (s *Store) editTask(ctx context.Context, id string, fn func(*sql.Conn) error) error {
	return s.write(ctx, func(c *sql.Conn) error {
		if _, err := findTask(ctx, c, id); err != nil {
			return err
		}
		return fn(c)
	})
}

func (s *Store) AddItem(ctx context.Context, task, kind, description string) (Item, error) {
	if (kind != "requirement" && kind != "plan") || strings.TrimSpace(description) == "" {
		return Item{}, ErrInvalid
	}
	item := Item{ID: newID(), Description: description}
	err := s.editTask(ctx, task, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO task_items(id,task_id,kind,description) VALUES(?,?,?,?)`, item.ID, task, kind, description)
		return err
	})
	return item, err
}

func (s *Store) FinishPlanItem(ctx context.Context, task, id string) (Item, error) {
	var item Item
	err := s.editTask(ctx, task, func(c *sql.Conn) error {
		return c.QueryRowContext(ctx, `UPDATE task_items SET done=1 WHERE task_id=? AND id=? AND kind='plan'
			RETURNING id,description,done`, task, id).Scan(&item.ID, &item.Description, &item.Done)
	})
	return item, err
}

func (s *Store) AddManualEvidence(ctx context.Context, task string, e ManualEvidence) (ManualEvidence, error) {
	if strings.TrimSpace(e.Source) == "" || strings.TrimSpace(e.Description) == "" {
		return ManualEvidence{}, ErrInvalid
	}
	switch e.Outcome {
	case "passed", "failed", "not-run", "unknown":
	default:
		return ManualEvidence{}, ErrInvalid
	}
	e.ID, e.RecordedAt = newID(), time.Now().UTC()
	err := s.editTask(ctx, task, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO manual_evidence(id,task_id,source,description,reference,outcome,recorded_at)
			VALUES(?,?,?,?,?,?,?)`, e.ID, task, e.Source, e.Description, e.Reference, e.Outcome, e.RecordedAt.Format(time.RFC3339Nano))
		return err
	})
	return e, err
}

// Resume reads a single database snapshot; immutable Markdown remains safe to
// read even when another process commits a newer revision.
func (s *Store) Resume(ctx context.Context, id string) (out TaskContext, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, classify(err)
	}
	defer tx.Rollback()
	if out.Task, err = findTask(ctx, tx, id); err != nil {
		return out, err
	}
	out.Documents, err = s.documents(ctx, tx, id)
	if err != nil {
		return out, err
	}
	items := func(kind string) ([]Item, error) {
		return collect(ctx, tx, func(r *sql.Rows) (i Item, err error) {
			err = r.Scan(&i.ID, &i.Description, &i.Done)
			return
		}, `SELECT id,description,done FROM task_items WHERE task_id=? AND kind=? ORDER BY rowid`, id, kind)
	}
	if out.Requirements, err = items("requirement"); err != nil {
		return out, err
	}
	if out.Plan, err = items("plan"); err != nil {
		return out, err
	}
	out.Evidence, err = collect(ctx, tx, func(r *sql.Rows) (e ManualEvidence, err error) {
		var recorded string
		if err = r.Scan(&e.ID, &e.Source, &e.Description, &e.Reference, &e.Outcome, &recorded); err != nil {
			return
		}
		e.RecordedAt, err = time.Parse(time.RFC3339Nano, recorded)
		return
	}, `SELECT id,source,description,reference,outcome,recorded_at FROM manual_evidence WHERE task_id=? ORDER BY rowid`, id)
	return out, err
}
