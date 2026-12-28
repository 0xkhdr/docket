package framework

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGeneric(t *testing.T) {
	var p FrameworkProfile = Generic{}
	if got, err := p.Detect(t.Context(), RepositoryView{Root: t.TempDir()}); err != nil || got.Confidence != Detected {
		t.Fatalf("Detect = %+v, %v", got, err)
	}
	checkPaths(t, p, map[string]ChangeCategory{
		"src/main.go": Code, "src/main_test.go": Tests, "docs/guide": Docs,
		".env.example": Configuration, "public/logo.svg": Assets, "composer.lock": Dependencies,
		"other": Unknown, "": Unknown, "../src/main.go": Unknown, "/src/main.go": Unknown,
		"src//main.go": Unknown, "src/./main.go": Unknown, "src/\x00.go": Unknown,
	})
	if !strings.Contains(p.SpecTemplate(), "Verification") {
		t.Fatal("generic template lacks verification")
	}
}

func TestLaravelDetection(t *testing.T) {
	for _, tc := range []struct {
		name, composer string
		markers        bool
		want           Confidence
	}{
		{"empty", "", false, NotDetected},
		{"unrelated", `{"description":"laravel/framework","require":{"laravel/pint":"^1"}}`, false, NotDetected},
		{"markers only", "", true, Uncertain},
		{"dependency", `{"require":{"laravel/framework":"^12.0"}}`, false, Detected},
		{"broken", `{"require":`, true, Uncertain},
		{"trailing content", `{"require":{"laravel/framework":"^12.0"}} {}`, false, Uncertain},
		{"oversize", `{"require":{"laravel/framework":"^12.0"}}` + strings.Repeat(" ", composerLimit), false, Uncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.composer != "" {
				writeFixture(t, root, "composer.json", tc.composer)
			}
			if tc.markers {
				writeFixture(t, root, "artisan", "#!/bin/sh\nexit 77\n")
				if err := os.Mkdir(filepath.Join(root, "routes"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			got, err := (Laravel{}).Detect(t.Context(), RepositoryView{Root: root})
			if err != nil || got.Confidence != tc.want || (tc.want != NotDetected && len(got.Signals) == 0) {
				t.Fatalf("Detect = %+v, %v; want %s", got, err, tc.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (Laravel{}).Detect(ctx, RepositoryView{Root: t.TempDir()}); err != context.Canceled {
		t.Fatalf("canceled Detect = %v", err)
	}
}

func TestLaravelClassification(t *testing.T) {
	var p FrameworkProfile = Laravel{}
	checkPaths(t, p, map[string]ChangeCategory{
		"database/migrations/deleted.php": Migrations, "app/Models/User.php": Models,
		"routes/api.php": Routes, "app/Http/Controllers/User.php": Controllers,
		"app/Http/Requests/Store.php": Requests, "app/Policies/User.php": Policies,
		"app/Events/Created.php": Events, "app/Listeners/Notify.php": Listeners,
		"app/Jobs/Notify.php": Jobs, "app/Queues/Notify.php": Jobs,
		"app/Services/Billing.php": Services, "app/Actions/Create.php": Actions,
		"tests/Feature/LoginTest.php": Tests, "modules/Custom.php": Code,
		"routes-old/api.php": Code, "app/models/User.php": Code, "other": Unknown,
	})
	if !strings.Contains(p.SpecTemplate(), "migrations") {
		t.Fatal("Laravel template lacks migrations")
	}
}

func checkPaths(t *testing.T, p FrameworkProfile, cases map[string]ChangeCategory) {
	t.Helper()
	for name, want := range cases {
		if got := p.Classify(name); len(got) != 1 || got[0] != want {
			t.Errorf("Classify(%q) = %v; want [%s]", name, got, want)
		}
	}
}
