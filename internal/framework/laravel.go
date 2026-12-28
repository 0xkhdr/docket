package framework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

const composerLimit = 256 * 1024

// Detect distinguishes a declared framework dependency from weaker layout
// hints. Unreadable markers are errors, not evidence against Laravel.
func (Laravel) Detect(ctx context.Context, repo RepositoryView) (Detection, error) {
	if err := ctx.Err(); err != nil {
		return Detection{}, err
	}
	root, err := os.OpenRoot(repo.Root)
	if err != nil {
		return Detection{}, fmt.Errorf("open Laravel worktree: %w", err)
	}
	defer root.Close()

	result := Detection{Confidence: NotDetected}
	declared, note, err := composerSignal(root)
	if err != nil {
		return Detection{}, fmt.Errorf("inspect composer.json: %w", err)
	}
	if note != "" {
		result.Signals = append(result.Signals, note)
		result.Confidence = Uncertain
	}
	for _, name := range []string{"artisan", "app", "routes", "database"} {
		if err := ctx.Err(); err != nil {
			return Detection{}, err
		}
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Detection{}, fmt.Errorf("inspect Laravel marker %s: %w", name, err)
		}
		if name == "artisan" && info.Mode().IsRegular() || name != "artisan" && info.IsDir() {
			result.Signals = append(result.Signals, name)
			result.Confidence = Uncertain
		}
	}
	if declared {
		result.Confidence = Detected
	}
	return result, ctx.Err()
}

func composerSignal(root *os.Root) (bool, string, error) {
	const name = "composer.json"
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	if !info.Mode().IsRegular() {
		return false, "composer.json is not a regular file", nil
	}
	if info.Size() > composerLimit {
		return false, "composer.json exceeds read limit", nil
	}
	file, err := openManifest(root, name)
	if err != nil {
		return false, "", err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return false, "", err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return false, "composer.json changed during inspection", nil
	}
	data, err := io.ReadAll(io.LimitReader(file, composerLimit+1))
	if err != nil {
		return false, "", err
	}
	if len(data) > composerLimit {
		return false, "composer.json exceeds read limit", nil
	}
	var manifest *struct {
		Require map[string]string `json:"require"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || manifest == nil {
		return false, "composer.json is invalid", nil
	}
	if strings.TrimSpace(manifest.Require["laravel/framework"]) != "" {
		return true, "composer.json requires laravel/framework", nil
	}
	return false, "", nil
}

func (Laravel) Classify(name string) []ChangeCategory {
	if !validGitPath(name) {
		return []ChangeCategory{Unknown}
	}
	for _, rule := range []struct {
		dir      string
		category ChangeCategory
	}{
		{"database/migrations", Migrations}, {"app/Models", Models},
		{"routes", Routes}, {"app/Http/Controllers", Controllers},
		{"app/Http/Requests", Requests}, {"app/Policies", Policies},
		{"app/Events", Events}, {"app/Listeners", Listeners},
		{"app/Jobs", Jobs}, {"app/Queues", Jobs}, {"app/Services", Services},
		{"app/Actions", Actions}, {"resources/views", Code},
	} {
		if under(name, rule.dir) {
			return []ChangeCategory{rule.category}
		}
	}
	if name == "artisan" {
		return []ChangeCategory{Code}
	}
	return []ChangeCategory{genericCategory(name)}
}

func (Laravel) SpecTemplate() string {
	return `## Goal and acceptance criteria
## Routes, controllers, validation, and authorization
## Models, migrations, and data compatibility
## Services, events, listeners, and queue behavior
## Feature and unit verification plan and evidence
## Deployment, rollback, and open questions
`
}
