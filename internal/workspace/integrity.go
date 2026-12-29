package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

const maxIntegrityRecoveryPaths = 100

type IntegrityReport struct {
	RevisionsChecked     int      `json:"revisions_checked"`
	RecoverablePaths     []string `json:"recoverable_paths"`
	RecoverableTruncated bool     `json:"recoverable_truncated"`
}

// VerifyIntegrity checks SQLite and committed Markdown without repairing either.
// Use OpenReadOnly to avoid reserving the writer. Recovery paths are advisory:
// a concurrent publisher may not yet have committed its Markdown to SQLite.
// For definitive recovery classification, run with publishers idle.
func (s *Store) VerifyIntegrity(ctx context.Context) (IntegrityReport, error) {
	report := IntegrityReport{RecoverablePaths: []string{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return report, err
	}
	defer tx.Rollback()

	if err := checkSQLiteIntegrity(ctx, tx); err != nil {
		return report, err
	}
	bodyErr := s.checkRevisionBodies(ctx, tx, &report)
	if bodyErr != nil && !errors.Is(bodyErr, ErrIntegrity) {
		return report, bodyErr
	}
	recoveryErr := s.findIntegrityRecoveryPaths(ctx, tx, &report)
	return report, errors.Join(bodyErr, recoveryErr)
}

func checkSQLiteIntegrity(ctx context.Context, tx *sql.Tx) error {
	// SQLite returns a single "ok" row on success. The first diagnostic is
	// sufficient on failure; don't collect an unbounded list of violations.
	var result string
	if err := tx.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&result); err != nil {
		return fmt.Errorf("SQLite integrity check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("%w: SQLite integrity check: %.1024q", ErrIntegrity, result)
	}

	var table, parent string
	var rowID sql.NullInt64 // NULL for WITHOUT ROWID tables.
	var key int
	err := tx.QueryRowContext(ctx, `PRAGMA foreign_key_check`).Scan(&table, &rowID, &parent, &key)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("SQLite foreign-key check: %w", err)
	default:
		row := "unavailable"
		if rowID.Valid {
			row = fmt.Sprint(rowID.Int64)
		}
		return fmt.Errorf("%w: SQLite foreign-key check: table %.256q row %s references %.256q (key %d)", ErrIntegrity, table, row, parent, key)
	}
}

func (s *Store) checkRevisionBodies(ctx context.Context, tx *sql.Tx, report *IntegrityReport) error {
	rows, err := tx.QueryContext(ctx, `SELECT path, sha256 FROM document_revisions ORDER BY docket_id, kind, revision`)
	if err != nil {
		return fmt.Errorf("list committed Markdown: %w", err)
	}
	defer rows.Close()

	var firstFailure error
	var failures int
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var path string
		var hash []byte
		if err := rows.Scan(&path, &hash); err != nil {
			return fmt.Errorf("read committed Markdown metadata: %w", err)
		}
		report.RevisionsChecked++
		if _, err := s.readRevisionBody(path, hash); err != nil {
			failures++
			if firstFailure == nil {
				firstFailure = err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list committed Markdown: %w", err)
	}
	if firstFailure != nil {
		return fmt.Errorf("%d committed Markdown revision(s) failed verification; first failure: %w", failures, firstFailure)
	}
	return nil
}

func (s *Store) findIntegrityRecoveryPaths(ctx context.Context, tx *sql.Tx, report *IntegrityReport) error {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return fmt.Errorf("inspect recovery paths: %w", err)
	}
	defer root.Close()

	// Walk only the managed tree, not an aliased documents directory.
	for _, path := range []string{"documents", "documents/dockets"} {
		info, err := root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect recovery directory: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: recovery path %q is not a directory", ErrIntegrity, path)
		}
	}
	err = fs.WalkDir(root.FS(), "documents/dockets", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() || (entry.Name() != publishedMarkdown && entry.Name() != stagedMarkdown) {
			return nil
		}
		var committed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM document_revisions WHERE path = ?)`, path).Scan(&committed); err != nil {
			return err
		}
		if !committed {
			if len(report.RecoverablePaths) == maxIntegrityRecoveryPaths {
				report.RecoverableTruncated = true
				return fs.SkipAll
			}
			report.RecoverablePaths = append(report.RecoverablePaths, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("inspect recovery paths: %w", err)
	}
	return nil
}
