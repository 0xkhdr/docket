package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const docketLifecycleSchema = `
ALTER TABLE dockets ADD COLUMN stage TEXT NOT NULL DEFAULT 'captured'
    CHECK (stage IN ('captured', 'investigating', 'designing', 'ready', 'implementing', 'verifying', 'ready_for_review', 'completed'));
ALTER TABLE dockets ADD COLUMN archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1));
ALTER TABLE dockets ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0);
ALTER TABLE dockets ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0 CHECK (blocked IN (0, 1));
ALTER TABLE dockets ADD COLUMN paused INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1));
CREATE INDEX dockets_by_project_visibility ON dockets(project_id, archived, title, id);
CREATE TABLE docket_lifecycle_history (
    activity_sequence INTEGER PRIMARY KEY REFERENCES activity(sequence),
    docket_id TEXT NOT NULL REFERENCES dockets(id),
    version INTEGER NOT NULL CHECK (version > 1),
    stage TEXT NOT NULL,
    archived INTEGER NOT NULL,
    blocked INTEGER NOT NULL,
    paused INTEGER NOT NULL,
    reason TEXT NOT NULL,
    UNIQUE (docket_id, version)
) STRICT;
`

const docketColumns = `id, project_id, title, stage, archived, version, blocked, paused`

var docketStages = [...]string{
	"captured", "investigating", "designing", "ready", "implementing",
	"verifying", "ready_for_review", "completed",
}

var ErrDocketVersionConflict = errors.New("docket version conflict")

func scanDocket(row recordScanner, d *Docket) error {
	return row.Scan(&d.ID, &d.ProjectID, &d.Title, &d.Stage, &d.Archived, &d.Version, &d.Blocked, &d.Paused)
}

// ArchiveDocket hides a Docket from active views without removing its history.
func (s *Store) ArchiveDocket(ctx context.Context, id string, expectedVersion int, reason string) (Docket, error) {
	return s.changeDocketLifecycle(ctx, id, expectedVersion, "docket.archive", reason, func(d *Docket, _ string) error {
		d.Archived = true
		return nil
	})
}

// RestoreDocket returns a Docket to active views at its preserved stage.
func (s *Store) RestoreDocket(ctx context.Context, id string, expectedVersion int, reason string) (Docket, error) {
	return s.changeDocketLifecycle(ctx, id, expectedVersion, "docket.restore", reason, func(d *Docket, _ string) error {
		d.Archived = false
		return nil
	})
}

// SetDocketStage changes the local stage without affecting flags or provider status.
func (s *Store) SetDocketStage(ctx context.Context, id string, expectedVersion int, stage, reason string) (Docket, error) {
	next := slices.Index(docketStages[:], stage)
	if next < 0 {
		return Docket{}, fmt.Errorf("%w: unknown Docket stage %q", ErrInvalid, stage)
	}
	return s.changeDocketLifecycle(ctx, id, expectedVersion, "docket.stage.set", reason, func(d *Docket, reason string) error {
		if d.Archived {
			return fmt.Errorf("%w: restore the Docket before changing its stage", ErrInvalid)
		}
		if stage != d.Stage && next != slices.Index(docketStages[:], d.Stage)+1 && reason == "" {
			return fmt.Errorf("%w: a reason is required to skip stages or move backward", ErrInvalid)
		}
		d.Stage = stage
		return nil
	})
}

// SetDocketFlags updates the two independent flags without changing local stage.
func (s *Store) SetDocketFlags(ctx context.Context, id string, expectedVersion int, blocked, paused bool, reason string) (Docket, error) {
	return s.changeDocketLifecycle(ctx, id, expectedVersion, "docket.flags.set", reason, func(d *Docket, _ string) error {
		if d.Archived {
			return fmt.Errorf("%w: restore the Docket before changing its flags", ErrInvalid)
		}
		d.Blocked, d.Paused = blocked, paused
		return nil
	})
}

func (s *Store) changeDocketLifecycle(ctx context.Context, id string, expected int, action, reason string, change func(*Docket, string) error) (Docket, error) {
	reason = strings.TrimSpace(reason)
	if id == "" || expected < 1 {
		return Docket{}, fmt.Errorf("%w: Docket ID and positive expected version required", ErrInvalid)
	}
	if len(reason) > 4096 || !utf8.ValidString(reason) {
		return Docket{}, fmt.Errorf("%w: reason must be UTF-8 and at most 4096 bytes", ErrInvalid)
	}
	var updated Docket
	err := s.transact(ctx, func(tx *sql.Tx) error {
		if err := scanDocket(tx.QueryRowContext(ctx, `SELECT `+docketColumns+` FROM dockets WHERE id = ?`, id), &updated); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: docket %q", ErrNotFound, id)
			}
			return err
		}
		if updated.Version != expected {
			return fmt.Errorf("%w: expected %d, current %d", ErrDocketVersionConflict, expected, updated.Version)
		}
		before := updated
		if err := change(&updated, reason); err != nil {
			return err
		}
		if before == updated {
			return nil
		}
		err := tx.QueryRowContext(ctx, `UPDATE dockets SET stage = ?, archived = ?, blocked = ?, paused = ?, version = version + 1
WHERE id = ? AND version = ? RETURNING version`, updated.Stage, updated.Archived, updated.Blocked, updated.Paused, id, expected).Scan(&updated.Version)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDocketVersionConflict
		}
		if err != nil {
			return err
		}
		sequence, err := recordActivity(ctx, tx, action, id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO docket_lifecycle_history
(activity_sequence, docket_id, version, stage, archived, blocked, paused, reason)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sequence, id, updated.Version, updated.Stage, updated.Archived, updated.Blocked, updated.Paused, reason)
		return err
	})
	if err != nil {
		return Docket{}, err
	}
	return updated, nil
}
