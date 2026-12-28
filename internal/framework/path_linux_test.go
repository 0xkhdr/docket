package framework

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestLinuxGitPathnames(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "routes"), 0700); err != nil {
		t.Fatal(err)
	}
	cases := map[string]ChangeCategory{
		"routes/- spaced\tline\n\xff.php":   Routes,
		"routes/" + `literal\backslash.php`: Routes,
		`routes\not-a-directory.php`:        Code,
		"file.php ":                         Unknown,
	}
	for name := range cases {
		writeFixture(t, root, name, "")
	}
	checkPaths(t, Laravel{}, cases)
	checkPaths(t, Generic{}, map[string]ChangeCategory{
		"routes/- spaced\tline\n\xff.php": Code,
		`routes\not-a-directory.php`:      Code,
		"file.php ":                       Unknown,
	})
}

func TestLinuxNonRegularManifest(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		outside, root := t.TempDir(), t.TempDir()
		writeFixture(t, outside, "composer.json", `{"require":{"laravel/framework":"^12.0"}}`)
		if err := os.Symlink(filepath.Join(outside, "composer.json"), filepath.Join(root, "composer.json")); err != nil {
			t.Fatal(err)
		}
		checkUncertain(t, root)
	})
	t.Run("fifo", func(t *testing.T) {
		root := t.TempDir()
		if err := syscall.Mkfifo(filepath.Join(root, "composer.json"), 0600); err != nil {
			t.Fatal(err)
		}
		checkUncertain(t, root)
	})
}

func checkUncertain(t *testing.T, root string) {
	t.Helper()
	got, err := (Laravel{}).Detect(t.Context(), RepositoryView{Root: root})
	if err != nil || got.Confidence != Uncertain {
		t.Fatalf("Detect = %+v, %v; want uncertain", got, err)
	}
}
