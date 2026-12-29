package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestVerifyIntegrityHistoricalMarkdown(t *testing.T) {
	root, writer, id := documentFixture(t)
	ctx := t.Context()
	for i, body := range []string{"first", "current"} {
		if _, err := writer.SaveDocument(ctx, id, "note", i, body); err != nil {
			t.Fatal(err)
		}
	}
	reader, err := OpenReadOnly(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	report, err := reader.VerifyIntegrity(ctx)
	if err != nil || report.RevisionsChecked != 2 || len(report.RecoverablePaths) != 0 || report.RecoverableTruncated {
		t.Fatalf("healthy history: %+v, %v", report, err)
	}
	var path string
	if err := writer.db.QueryRowContext(ctx, `SELECT path FROM document_revisions WHERE revision = 1`).Scan(&path); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, path)
	if err := os.Chmod(old, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err = reader.VerifyIntegrity(ctx)
	if !errors.Is(err, ErrIntegrity) || !strings.Contains(err.Error(), path) || report.RevisionsChecked != 2 {
		t.Fatalf("corrupt old revision: %+v, %v", report, err)
	}
}

func TestVerifyIntegrityRecoveryIsBoundedAndPreservesArtifacts(t *testing.T) {
	root, s, id := documentFixture(t)
	orphan, err := s.publishDocument(Document{DocketID: id, Kind: "note", Revision: 1, Body: "uncommitted"})
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(filepath.Dir(orphan), stagedMarkdown)
	if err := os.WriteFile(filepath.Join(root, stage), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := s.VerifyIntegrity(t.Context())
	if err != nil || report.RecoverableTruncated || !slices.Equal(report.RecoverablePaths, []string{orphan, filepath.ToSlash(stage)}) {
		t.Fatalf("recovery paths: %+v, %v", report, err)
	}

	for i := range maxIntegrityRecoveryPaths {
		path := filepath.Join(root, filepath.Dir(filepath.Dir(orphan)), fmt.Sprintf("r%06d-test", 2+i), publishedMarkdown)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	report, err = s.VerifyIntegrity(t.Context())
	if err != nil || !report.RecoverableTruncated || len(report.RecoverablePaths) != maxIntegrityRecoveryPaths {
		t.Fatalf("bounded recovery paths: %+v, %v", report, err)
	}
	for path, expected := range map[string]string{orphan: "uncommitted", stage: "partial"} {
		if b, err := os.ReadFile(filepath.Join(root, path)); err != nil || string(b) != expected {
			t.Fatalf("artifact %q changed: %q, %v", path, b, err)
		}
	}
}

func TestVerifyIntegrityForeignKeys(t *testing.T) {
	root, writer, id := documentFixture(t)
	ctx := t.Context()
	if _, err := writer.SaveDocument(ctx, id, "note", 0, "body"); err != nil {
		t.Fatal(err)
	}
	conn, err := writer.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM document_revisions`); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.VerifyIntegrity(ctx); !errors.Is(err, ErrIntegrity) || !strings.Contains(err.Error(), "foreign-key check") {
		t.Fatalf("expected foreign-key violation, got %v", err)
	}
}
