package gitobserve

import "testing"

func TestDetectProfile(t *testing.T) {
	for _, tc := range []struct {
		manifest string
		want     Profile
		bad      bool
	}{
		{`{"require":{"laravel/framework":"^12.0"}}`, Laravel, false},
		{`{"require-dev":{"laravel/framework":"^12.0"},"description":"laravel/framework"}`, Generic, false},
		{`{"require":{"laravel/pint":"^1"}}`, Generic, false},
		{`{"require":{"laravel/framework":null}}`, Generic, true},
		{`{"require":`, Generic, true},
		{`{} {}`, Generic, true},
	} {
		if got, err := DetectProfile([]byte(tc.manifest)); got != tc.want || (err != nil) != tc.bad {
			t.Errorf("%s: %s, %v", tc.manifest, got, err)
		}
	}
	if got, err := DetectProfile(nil); got != Generic || err != nil {
		t.Fatalf("absent manifest: %s, %v", got, err)
	}
}

func TestClassify(t *testing.T) {
	for name, want := range map[string]Category{
		"app/Models/User.php": Models, "database/migrations/removed.php": Migrations,
		"routes/api.php": Routes, "app/Http/Controllers/User.php": Controllers,
		"app/Http/Requests/Store.php": Requests, "app/Policies/User.php": Policies,
		"app/Events/Created.php": Events, "app/Listeners/Notify.php": Listeners,
		"app/Jobs/Notify.php": Jobs, "app/Queues/Notify.php": Jobs, "app/Services/Billing.php": Services,
		"app/Actions/Create.php": Actions, "routes-old/api.php": Code, "../routes/api.php": Unknown,
		"routes//api.php": Unknown, "src/run_test.go": Tests, "tests/Feature/LoginTest.php": Tests,
		"docs/guide": Docs, ".env.example": Configuration, "public/logo.svg": Assets,
		"composer.lock": Dependencies, "app/Other.php": Code,
	} {
		if got := Laravel.Classify(name); got != want {
			t.Errorf("Classify(%q) = %s, want %s", name, got, want)
		}
	}
	change := Change{XY: "R.", Path: "app/Models/User.php", OriginalPath: "app/Services/User.php"}
	if got := Laravel.Hint(change); got.Category != Models || got.OriginalCategory != Services || got.Change != change {
		t.Fatalf("rename hint: %+v", got)
	}
	if got := Generic.Classify(change.Path); got != Code {
		t.Fatalf("Generic classified Laravel convention as %s", got)
	}
}
