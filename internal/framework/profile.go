// Package framework classifies Git paths without inspecting the changed files.
package framework

import (
	"context"
	"path"
	"strings"
)

// RepositoryView identifies the root of the checked-out Git worktree.
type RepositoryView struct {
	Root string
}

type Confidence string

const (
	NotDetected Confidence = "not_detected"
	Uncertain   Confidence = "uncertain"
	Detected    Confidence = "detected"
)

type Detection struct {
	Confidence Confidence
	Signals    []string
}

type ChangeCategory string

const (
	Code          ChangeCategory = "code"
	Tests         ChangeCategory = "tests"
	Docs          ChangeCategory = "docs"
	Configuration ChangeCategory = "configuration"
	Assets        ChangeCategory = "assets"
	Dependencies  ChangeCategory = "dependencies"
	Unknown       ChangeCategory = "unknown"
	Migrations    ChangeCategory = "migrations"
	Models        ChangeCategory = "models"
	Routes        ChangeCategory = "routes"
	Controllers   ChangeCategory = "controllers"
	Requests      ChangeCategory = "requests"
	Policies      ChangeCategory = "policies"
	Events        ChangeCategory = "events"
	Listeners     ChangeCategory = "listeners"
	Jobs          ChangeCategory = "jobs"
	Services      ChangeCategory = "services"
	Actions       ChangeCategory = "actions"
)

// FrameworkProfile can be selected explicitly by the caller instead of inferred.
type FrameworkProfile interface {
	Detect(context.Context, RepositoryView) (Detection, error)
	// Classify accepts a raw, slash-separated repository-relative Git path.
	// Categories are hints, not verification of behavior or coverage.
	Classify(string) []ChangeCategory
	SpecTemplate() string
}

type Generic struct{}
type Laravel struct{}

var (
	_ FrameworkProfile = Generic{}
	_ FrameworkProfile = Laravel{}
)

func (Generic) Detect(ctx context.Context, _ RepositoryView) (Detection, error) {
	if err := ctx.Err(); err != nil {
		return Detection{}, err
	}
	return Detection{Confidence: Detected}, nil
}

func validGitPath(name string) bool {
	// fs.ValidPath rejects non-UTF-8 names, which Git on Linux can report.
	if name == "" || strings.IndexByte(name, 0) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func under(name, dir string) bool { return strings.HasPrefix(name, dir+"/") }

func (Generic) Classify(name string) []ChangeCategory {
	if !validGitPath(name) {
		return []ChangeCategory{Unknown}
	}
	return []ChangeCategory{genericCategory(name)}
}

func genericCategory(name string) ChangeCategory {
	base := strings.ToLower(path.Base(name))
	ext := path.Ext(base)
	switch base {
	case "go.mod", "go.sum", "composer.json", "composer.lock", "package.json",
		"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "cargo.toml", "cargo.lock",
		"gemfile", "gemfile.lock", "requirements.txt", "pyproject.toml", "poetry.lock":
		return Dependencies
	}
	for dir := range strings.SplitSeq(path.Dir(name), "/") {
		switch dir {
		case "test", "tests", "__tests__", "spec":
			return Tests
		}
	}
	if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "test.php") ||
		strings.HasPrefix(base, "test_") && ext == ".py" ||
		strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return Tests
	}
	if under(name, "docs") || base == "readme" || base == "license" {
		return Docs
	}
	if under(name, "config") || under(name, ".github") || base == ".env" ||
		strings.HasPrefix(base, ".env.") || base == "dockerfile" {
		return Configuration
	}
	switch ext {
	case ".md", ".rst", ".adoc":
		return Docs
	case ".json", ".yaml", ".yml", ".toml", ".ini", ".xml":
		return Configuration
	case ".css", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico", ".woff", ".woff2":
		return Assets
	case ".go", ".php", ".js", ".jsx", ".ts", ".tsx", ".vue", ".py", ".rb", ".rs",
		".java", ".kt", ".cs", ".c", ".cpp", ".h", ".sh", ".sql", ".html":
		return Code
	default:
		return Unknown
	}
}

func (Generic) SpecTemplate() string {
	return `## Goal and acceptance criteria
## Scope and affected components
## Implementation and compatibility
## Verification plan and evidence
## Rollout, rollback, and open questions
`
}
