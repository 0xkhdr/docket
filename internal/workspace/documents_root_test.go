package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func documentTestSymlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

func TestLiveDocumentRejectsInvalidRevisionRoutes(t *testing.T) {
	for _, route := range []string{"directory body", "symlink body", "redirected directory"} {
		t.Run(route, func(t *testing.T) {
			root, s, id := documentFixture(t)
			ctx := t.Context()
			if _, err := s.SaveDocument(ctx, id, "note", 0, "original"); err != nil {
				t.Fatal(err)
			}
			var rel string
			if err := s.db.QueryRowContext(ctx, "SELECT path FROM document_revisions").Scan(&rel); err != nil {
				t.Fatal(err)
			}
			body := filepath.Join(root, filepath.FromSlash(rel))
			switch route {
			case "directory body", "symlink body":
				if err := os.Rename(body, body+".original"); err != nil {
					t.Fatal(err)
				}
				if route == "directory body" {
					if err := os.Mkdir(body, 0700); err != nil {
						t.Fatal(err)
					}
				} else {
					documentTestSymlink(t, filepath.Base(body)+".original", body)
				}
			case "redirected directory":
				dir := filepath.Dir(body)
				outside := t.TempDir()
				if err := os.WriteFile(filepath.Join(outside, filepath.Base(body)), []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(dir, dir+".original"); err != nil {
					t.Fatal(err)
				}
				documentTestSymlink(t, outside, dir)
			}

			if _, err := s.ReadDocument(ctx, id, "note"); !errors.Is(err, ErrIntegrity) {
				t.Fatalf("read error = %v; want ErrIntegrity", err)
			}
			if _, err := s.SaveDocument(ctx, id, "note", 1, "replacement"); !errors.Is(err, ErrIntegrity) {
				t.Fatalf("save error = %v; want ErrIntegrity", err)
			}
		})
	}
}

func TestLiveDocumentPublicationRejectsRedirectedDirectory(t *testing.T) {
	root, s, id := documentFixture(t)
	ctx := t.Context()
	outside := t.TempDir()
	documents := filepath.Join(root, "documents")
	if err := os.MkdirAll(documents, 0700); err != nil {
		t.Fatal(err)
	}
	documentTestSymlink(t, outside, filepath.Join(documents, "dockets"))

	if _, err := s.SaveDocument(ctx, id, "note", 0, "new"); err == nil {
		t.Fatal("save succeeded through a directory outside the workspace")
	}
	if _, err := s.ReadDocument(ctx, id, "note"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read after rejected publication = %v; want ErrNotFound", err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("outside directory entries = %v, %v; want empty directory", entries, err)
	}
}
