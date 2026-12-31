package report

import (
	"strings"
	"testing"
	"time"
)

func contains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in:\n%s", s, got)
		}
	}
}

func TestStandupWindowAndOrder(t *testing.T) {
	start := time.Date(2026, 5, 2, 23, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	in := StandupInput{
		Window: Window{start, end, time.FixedZone("UTC+02", 7200)},
		Activity: []Activity{
			{end.Add(-time.Nanosecond), "latest"},
			{start.Add(-time.Nanosecond), "excluded-before"},
			{end, "excluded-end"},
			{start, "first"},
			{start, "second"},
			{time.Time{}, "excluded-undated"},
		},
		Blockers: []string{"Waiting on review"}, NextAction: "Ask reviewer",
	}
	got, err := RenderStandup(in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := RenderStandup(in)
	if err != nil || again != got || in.Activity[0].Description != "latest" {
		t.Fatal("render changed input or produced a different result")
	}
	contains(t, got, `From (inclusive): "2026-05-03T01:00:00+02:00"`,
		`Until (exclusive): "2026-05-03T02:00:00+02:00"`,
		`Activity: "first"`, `Activity: "second"`, `Activity: "latest"`,
		`Blocker: "Waiting on review"`, `Next action: "Ask reviewer"`)
	if strings.Contains(got, "excluded-") ||
		strings.Index(got, `"first"`) >= strings.Index(got, `"second"`) ||
		strings.Index(got, `"second"`) >= strings.Index(got, `"latest"`) {
		t.Fatalf("wrong selection or order:\n%s", got)
	}

	for _, w := range []Window{{start, end, nil}, {start, start, time.UTC}, {end, start, time.UTC}, {time.Time{}, end, time.UTC}} {
		if got, err := RenderStandup(StandupInput{Window: w}); err == nil || got != "" {
			t.Errorf("accepted invalid window: %+v", w)
		}
	}
	empty, err := RenderStandup(StandupInput{Window: in.Window})
	if err != nil {
		t.Fatal(err)
	}
	contains(t, empty, "Unknown — no dated activity", "Unknown — no blocker information", "Next action: Unknown")
}

func TestDraftEvidence(t *testing.T) {
	in := DraftInput{
		Purpose: "Add a local draft", Commit: "new",
		Requirements: []Requirement{{ID: "R1", Revision: "2"}, {ID: "R2", Revision: "1"}},
		SelectedEvidence: []Evidence{
			{ID: "old-commit", Source: "CI", Commit: "old", RequirementID: "R1", RequirementRevision: "2", Outcome: Passed},
			{ID: "old-requirement", Source: "reviewer", Commit: "new", RequirementID: "R1", RequirementRevision: "1", Outcome: Failed},
			{ID: "manual", Source: "reviewer", RequirementID: "R1", Outcome: NotRun},
			{ID: "omit-unattributed", Source: " ", RequirementID: "R2", Outcome: Passed},
		},
	}
	got := RenderMRPR(in)
	if got != RenderMRPR(in) || strings.Contains(got, "omit-unattributed") {
		t.Fatalf("unstable rendering or unattributed evidence:\n%s", got)
	}
	contains(t, got,
		`Requirement: "R2"`+"\n    Revision: \"1\"\n    Description: Unknown\n    Evidence: Unknown",
		"Outcome: Reported pass (unverified)\n    Recorded commit: \"old\"\n    Commit freshness: Stale",
		"Outcome: Reported failure (unverified)\n    Recorded commit: \"new\"\n    Commit freshness: Current",
		"Recorded requirement revision: \"1\"\n    Requirement freshness: Stale",
		"Recorded requirement revision: \"2\"\n    Requirement freshness: Current",
		"Outcome: Not run\n    Recorded commit: Unknown\n    Commit freshness: Unknown",
		"Recorded requirement revision: Unknown\n    Requirement freshness: Unknown",
		"Selections without a source were omitted.", "Risks: Unknown", "Compatibility: Unknown")
	contains(t, RenderMRPR(DraftInput{}), "Unknown — no attributed evidence selected.")
}

func TestDraftDoesNotGuessRequirementRevision(t *testing.T) {
	got := RenderMRPR(DraftInput{
		Requirements: []Requirement{{ID: "duplicate", Revision: "1"}, {ID: "duplicate", Revision: "2"}},
		SelectedEvidence: []Evidence{
			{Source: "runner", RequirementID: "duplicate", RequirementRevision: "1"},
			{Source: "runner", RequirementID: "missing", RequirementRevision: "1"},
		},
	})
	if strings.Count(got, "Requirement freshness: Unknown") != 2 {
		t.Fatalf("guessed a requirement revision:\n%s", got)
	}
}

func TestLiteralFields(t *testing.T) {
	payload := "```\r\n~~~\t<script>x</script>\u0085[unsafe](javascript:x)\u2028![x](https://example.test/pixel)\u2029\n# @someone\u202e\xff"
	from := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
	standup, err := RenderStandup(StandupInput{
		Window:   Window{from, from.Add(time.Hour), time.FixedZone(payload, 0)},
		Activity: []Activity{{from, payload}}, Blockers: []string{payload}, NextAction: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	draft := RenderMRPR(DraftInput{
		Purpose: payload, Commit: payload, Risks: payload, Compatibility: payload,
		Requirements: []Requirement{{payload, payload, payload}},
		SelectedEvidence: []Evidence{{
			ID: payload, Source: payload, Description: payload, Reference: payload,
			Commit: payload, RequirementID: payload, RequirementRevision: payload, Outcome: Outcome(255),
		}},
	})
	for _, got := range []string{standup, draft} {
		if strings.ContainsAny(got, "\r\t\u0085\u2028\u2029\u202e") || strings.Contains(got, "\xff") {
			t.Fatalf("raw control or invalid byte in output: %q", got)
		}
		for _, token := range []string{"```", "~~~", "<script>", "[unsafe]", "![x]", "https://", "@someone", `\xff`} {
			contains(t, got, token)
			for _, line := range strings.Split(got, "\n") {
				if strings.Contains(line, token) && !strings.HasPrefix(line, "    ") {
					t.Errorf("payload outside literal block: %q", line)
				}
			}
		}
	}
	contains(t, draft, "Outcome: Unknown")
}
