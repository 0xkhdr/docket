// Package report renders local, editable Markdown drafts from supplied data.
package report

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// ChangeSummary contains workflow facts selected by the caller, not inferred
// from the evidence list. References are displayed as inert text.
type ChangeSummary struct {
	Title, Why, SourceTask, Scope                  string
	KeyChanges, AcceptedDecisions, References      []string
	SchemaConfig, Compatibility, Deployment, Risks string
	Requirements                                   []Requirement
}

type Requirement struct {
	ID, Description string
	// Revision identifies the current version of this requirement.
	Revision string
}

type TargetKind string

const (
	Commit      TargetKind = "commit"
	WorkingTree TargetKind = "working tree"
)

// Target identifies the code the evidence concerns. A working-tree revision
// must identify a snapshot of its contents, not just HEAD, a branch, or a path.
type Target struct {
	Kind     TargetKind
	Revision string
}

type Outcome string

const (
	// NoOutcome denotes an observation, not verification (e.g. a diff or commit).
	NoOutcome Outcome = ""
	Unknown   Outcome = "unknown"
	NotRun    Outcome = "not run"
	Passed    Outcome = "passed"
	Failed    Outcome = "failed"
)

// Evidence is one attributed observation or explicit verification result.
// Only set Outcome to a verification status for actual verification records,
// not for plans, path classifications, commits, or other Git observations.
type Evidence struct {
	ID, Description, Source, Reference string
	CapturedAt                         time.Time
	RequirementID, RequirementRevision string
	DecisionID                         string
	Target                             Target
	Outcome                            Outcome
	// Observed means directly observed by the named source, not executed by
	// this renderer. Leave false for agent reports and other unverified claims.
	Observed bool
}

// DraftInput is an already selected workflow summary and its evidence.
// Evidence captured before From or at/after Until is excluded. A zero bound
// is open; undated evidence is included only when both bounds are open.
type DraftInput struct {
	Summary     ChangeSummary
	Evidence    []Evidence
	Target      Target
	From, Until time.Time
}

// RenderMRPR returns an editable draft without performing any I/O. It
// preserves caller-selected ordering, normalizes timestamps to UTC, and never
// turns a reference into an active Markdown link.
func RenderMRPR(in DraftInput) string {
	var b strings.Builder
	b.WriteString("# MR/PR draft\n\nReview and edit before publishing.\n\n")
	s := in.Summary
	section(&b, "Title", s.Title)
	section(&b, "Why and source task", field("Why", s.Why), field("Source task", s.SourceTask))
	section(&b, "Scope", s.Scope)
	section(&b, "Key changes", s.KeyChanges...)
	section(&b, "Accepted decisions", s.AcceptedDecisions...)
	section(&b, "Schema and configuration", s.SchemaConfig)
	section(&b, "Compatibility", s.Compatibility)
	section(&b, "Deployment", s.Deployment)
	section(&b, "Outstanding risks", s.Risks)
	section(&b, "References", s.References...)
	b.WriteString("## Verification and evidence\n\n")
	literal(&b, "Current target: "+targetLabel(in.Target), "Evidence window: "+bound(in.From, "unbounded")+" (inclusive) to "+bound(in.Until, "unbounded")+" (exclusive)")

	revisions := make(map[string]string, len(s.Requirements))
	for _, req := range s.Requirements {
		revisions[req.ID] = req.Revision
	}
	hasVerification := make(map[string]bool)
	verificationCount := 0
	for _, e := range in.Evidence {
		if !in.includes(e.CapturedAt) {
			continue
		}
		if e.Outcome != NoOutcome {
			verificationCount++
			if e.RequirementID != "" {
				hasVerification[e.RequirementID] = true
			}
		}
		fmt.Fprintf(&b, "**%s** · **%s**\n\n", outcomeLabel(e), freshness(e, in.Target, revisions))
		lines := []string{
			field("Evidence", e.ID), field("Details", e.Description),
			field("Source", e.Source), "Captured: " + bound(e.CapturedAt, "Unknown"),
			"Target: " + targetLabel(e.Target),
		}
		if e.RequirementID != "" {
			lines = append(lines, field("Requirement", e.RequirementID), field("Requirement revision", e.RequirementRevision))
		}
		if e.DecisionID != "" {
			lines = append(lines, field("Decision", e.DecisionID))
		}
		if e.Reference != "" {
			lines = append(lines, field("Reference", e.Reference))
		}
		literal(&b, lines...)
	}
	if verificationCount == 0 {
		b.WriteString("**Unknown** — no verification records in the selected window.\n\n")
	}
	for _, req := range s.Requirements {
		if req.ID == "" || !hasVerification[req.ID] {
			b.WriteString("**Unknown** — no verification record for requirement.\n\n")
			literal(&b, field("Requirement", req.ID), field("Description", req.Description))
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (in DraftInput) includes(t time.Time) bool {
	if t.IsZero() {
		return in.From.IsZero() && in.Until.IsZero()
	}
	return (in.From.IsZero() || !t.Before(in.From)) &&
		(in.Until.IsZero() || t.Before(in.Until))
}

func outcomeLabel(e Evidence) string {
	switch e.Outcome {
	case NoOutcome:
		return "Observation only"
	case NotRun:
		return "Not run"
	case Passed, Failed:
		if !e.Observed || strings.TrimSpace(e.Source) == "" || e.CapturedAt.IsZero() {
			if e.Outcome == Passed {
				return "Reported pass (unverified)"
			}
			return "Reported failure (unverified)"
		}
		if e.Outcome == Passed {
			return "Observed pass"
		}
		return "Observed failure"
	default:
		return "Unknown"
	}
}

func freshness(e Evidence, target Target, revisions map[string]string) string {
	current := knownTarget(e.Target) && knownTarget(target)
	if current && e.Target != target {
		return "Stale — review needed"
	}
	if e.RequirementID != "" {
		revision := revisions[e.RequirementID]
		if revision != "" && e.RequirementRevision != "" && revision != e.RequirementRevision {
			return "Stale — review needed"
		}
		current = current && revision != "" && e.RequirementRevision != ""
	}
	if !current || e.CapturedAt.IsZero() {
		return "Freshness unknown"
	}
	return "Current revision"
}

func knownTarget(t Target) bool {
	return (t.Kind == Commit || t.Kind == WorkingTree) && strings.TrimSpace(t.Revision) != ""
}

func targetLabel(t Target) string {
	if !knownTarget(t) {
		return "Unknown"
	}
	return string(t.Kind) + " " + t.Revision
}

func bound(t time.Time, missing string) string {
	if t.IsZero() {
		return missing
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func field(label, value string) string {
	if strings.TrimSpace(value) == "" {
		value = "Unknown / not assessed"
	}
	return label + ": " + value
}

func section(b *strings.Builder, heading string, values ...string) {
	fmt.Fprintf(b, "## %s\n\n", heading)
	count := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			literal(b, value)
			count++
		}
	}
	if count == 0 {
		b.WriteString("**Unknown / not assessed**\n\n")
	}
}

// Indent every physical line so even fences, HTML, links, and hosting-specific
// autolinks are displayed as code. Normalize line separators before indenting,
// and replace non-printing controls (including bidi formatting controls).
func literal(b *strings.Builder, values ...string) {
	for _, value := range values {
		value = strings.ReplaceAll(value, "\r\n", "\n")
		value = strings.Map(func(r rune) rune {
			switch r {
			case '\r', '\u0085', '\u2028', '\u2029':
				return '\n'
			case '\n', '\t':
				return r
			}
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return '\uFFFD'
			}
			return r
		}, value)
		for _, line := range strings.Split(value, "\n") {
			b.WriteString("    " + line + "\n")
		}
	}
	b.WriteByte('\n')
}
