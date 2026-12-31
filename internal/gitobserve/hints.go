package gitobserve

import (
	"encoding/json"
	"errors"
	"path"
	"strings"
)

type Profile string

const (
	Generic Profile = "generic"
	Laravel Profile = "laravel"

	// MaxComposerBytes is the maximum manifest size accepted by DetectProfile.
	MaxComposerBytes = 1 << 20
)

// DetectProfile examines caller-provided composer.json bytes only. An absent
// manifest (nil) or no direct runtime dependency yields Generic. An unreadable
// or unsuitable manifest should not be treated as proof Laravel is absent;
// malformed or oversized input returns Generic and an error.
func DetectProfile(composerJSON []byte) (Profile, error) {
	if composerJSON == nil {
		return Generic, nil
	}
	if len(composerJSON) > MaxComposerBytes {
		return Generic, errors.New("Composer manifest exceeds size limit")
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(composerJSON, &manifest); err != nil || manifest == nil {
		return Generic, errors.New("expected a Composer manifest object")
	}
	if raw, ok := manifest["require"]; ok {
		var require map[string]json.RawMessage
		if err := json.Unmarshal(raw, &require); err != nil || require == nil {
			return Generic, errors.New("expected a Composer require object")
		}
		if raw, ok := require["laravel/framework"]; ok {
			var constraint string
			if err := json.Unmarshal(raw, &constraint); err != nil || strings.TrimSpace(constraint) == "" {
				return Generic, errors.New("expected a Laravel dependency constraint")
			}
			return Laravel, nil
		}
	}
	return Generic, nil
}

type Category string

const (
	Unknown       Category = "unknown"
	Code          Category = "code"
	Tests         Category = "tests"
	Docs          Category = "docs"
	Configuration Category = "configuration"
	Assets        Category = "assets"
	Dependencies  Category = "dependencies"
	Migrations    Category = "migrations"
	Models        Category = "models"
	Routes        Category = "routes"
	Controllers   Category = "controllers"
	Requests      Category = "requests"
	Policies      Category = "policies"
	Events        Category = "events"
	Listeners     Category = "listeners"
	Jobs          Category = "jobs"
	Services      Category = "services"
	Actions       Category = "actions"
)

// Hint classifies a change's current and, for renames/copies, original path
// independently. Categories are descriptive; they say nothing about verification.
type Hint struct {
	Change
	Category, OriginalCategory Category
}

func (p Profile) Hint(change Change) Hint {
	return Hint{Change: change, Category: p.Classify(change.Path), OriginalCategory: p.Classify(change.OriginalPath)}
}

// Classify uses case-sensitive Git-relative directory conventions and does not
// open the path. It works for deleted files and raw non-UTF-8 names.
func (p Profile) Classify(name string) Category {
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") ||
		strings.HasPrefix(name, "/") || strings.ContainsRune(name, 0) || path.Clean(name) != name {
		return Unknown
	}
	base := path.Base(name)
	ext := strings.ToLower(path.Ext(base))
	if strings.HasPrefix(name, "tests/") || strings.Contains(name, "/tests/") ||
		strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "Test.php") ||
		strings.HasPrefix(base, "test_") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return Tests
	}
	if p == Laravel {
		for _, rule := range laravelPaths {
			if strings.HasPrefix(name, rule.prefix) {
				return rule.category
			}
		}
	}
	switch base {
	case "composer.json", "composer.lock", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock",
		"go.mod", "go.sum", "Cargo.toml", "Cargo.lock", "Gemfile", "Gemfile.lock", "pyproject.toml", "requirements.txt":
		return Dependencies
	}
	switch {
	case strings.HasPrefix(name, "docs/") || ext == ".md" || ext == ".rst":
		return Docs
	case strings.HasPrefix(name, "config/") || base == ".env" || strings.HasPrefix(base, ".env.") ||
		ext == ".yaml" || ext == ".yml" || ext == ".toml" || ext == ".ini":
		return Configuration
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico", ".woff", ".woff2", ".css", ".scss":
		return Assets
	case ".php", ".go", ".rs", ".js", ".jsx", ".ts", ".tsx", ".py", ".rb", ".java", ".kt",
		".c", ".h", ".cc", ".cpp", ".cs", ".swift", ".sh", ".sql", ".html", ".vue":
		return Code
	default:
		return Unknown
	}
}

var laravelPaths = [...]struct {
	prefix   string
	category Category
}{
	{"database/migrations/", Migrations},
	{"app/Models/", Models},
	{"routes/", Routes},
	{"app/Http/Controllers/", Controllers},
	{"app/Http/Requests/", Requests},
	{"app/Policies/", Policies},
	{"app/Events/", Events},
	{"app/Listeners/", Listeners},
	{"app/Jobs/", Jobs},
	{"app/Queues/", Jobs},
	{"app/Services/", Services},
	{"app/Actions/", Actions},
}
