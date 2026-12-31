package report

import "time"

type Outcome uint8

const (
	Unknown Outcome = iota
	NotRun
	Passed
	Failed
)

type Requirement struct {
	ID, Revision, Description string
}

// Evidence describes one selected record, not an assertion by the renderer.
// Commit and RequirementRevision describe what the record actually addressed,
// not the revisions that happened to be current when the draft was requested.
type Evidence struct {
	ID, Source, Description, Reference string
	RecordedAt                         time.Time
	Commit                             string
	RequirementID, RequirementRevision string
	Outcome                            Outcome
}

type DraftInput struct {
	Purpose, Commit      string
	Requirements         []Requirement
	SelectedEvidence     []Evidence
	Risks, Compatibility string
}

// RenderMRPR preserves caller order for requirements and selected evidence.
// Revision identifiers are opaque and must match exactly; callers should
// supply canonical commit IDs. Freshness is not verification.
func RenderMRPR(in DraftInput) string {
	var m markdown
	m.line("# MR/PR draft")
	m.section("Purpose")
	m.field("Purpose", in.Purpose)
	m.field("Target commit", in.Commit)
	m.line("")
	m.section("Requirements")
	if len(in.Requirements) == 0 {
		m.line("Unknown — no requirements supplied.")
	}

	requirements := make(map[string][]Requirement)
	links := make(map[string]bool)
	for _, r := range in.Requirements {
		requirements[r.ID] = append(requirements[r.ID], r)
	}
	for _, e := range in.SelectedEvidence {
		if present(e.Source) && present(e.RequirementID) && len(requirements[e.RequirementID]) == 1 {
			links[e.RequirementID] = true
		}
	}
	for _, r := range in.Requirements {
		m.field("Requirement", r.ID)
		m.field("Revision", r.Revision)
		m.field("Description", r.Description)
		if !links[r.ID] {
			m.WriteString("    Evidence: Unknown (no unambiguous attributed selection)\n")
		}
		m.line("")
	}

	m.section("Selected evidence")
	m.line("Outcomes are reported by the named sources, not independently verified. Revision matches do not establish verification.")
	shown, omitted := false, false
	for _, e := range in.SelectedEvidence {
		if !present(e.Source) {
			omitted = true
			continue
		}
		shown = true
		m.field("Evidence", e.ID)
		m.field("Source", e.Source)
		m.timestamp("Recorded at (UTC)", e.RecordedAt.UTC())
		m.field("Description", e.Description)
		m.field("Reference", e.Reference)
		m.WriteString("    Outcome: " + outcome(e.Outcome) + "\n")
		m.field("Recorded commit", e.Commit)
		m.WriteString("    Commit freshness: " + freshness(in.Commit, e.Commit) + "\n")
		if present(e.RequirementID) || present(e.RequirementRevision) {
			m.field("Requirement", e.RequirementID)
			m.field("Recorded requirement revision", e.RequirementRevision)
			var current string
			if rows := requirements[e.RequirementID]; present(e.RequirementID) && len(rows) == 1 {
				current = rows[0].Revision
			}
			m.WriteString("    Requirement freshness: " + freshness(current, e.RequirementRevision) + "\n")
		} else {
			m.WriteString("    Requirement freshness: Not applicable (no requirement linked)\n")
		}
		m.line("")
	}
	if !shown {
		m.line("Unknown — no attributed evidence selected.")
	}
	if omitted {
		m.line("Selections without a source were omitted.")
	}
	m.section("Risks")
	m.field("Risks", in.Risks)
	m.line("")
	m.section("Compatibility")
	m.field("Compatibility", in.Compatibility)
	return m.String()
}

func outcome(v Outcome) string {
	switch v {
	case NotRun:
		return "Not run"
	case Passed:
		return "Reported pass (unverified)"
	case Failed:
		return "Reported failure (unverified)"
	default:
		return "Unknown"
	}
}

func freshness(current, recorded string) string {
	switch {
	case !present(current) || !present(recorded):
		return "Unknown"
	case current != recorded:
		return "Stale (revision differs)"
	default:
		return "Current (revision matches)"
	}
}
