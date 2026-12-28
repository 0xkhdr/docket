package report

import (
	"strings"
	"testing"
	"time"
)

func TestRenderMRPRVerification(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	target := Target{Kind: Commit, Revision: "current"}
	draft := RenderMRPR(DraftInput{
		Target: target,
		Summary: ChangeSummary{
			Title: "A change", KeyChanges: []string{"Planned: run tests"},
			Requirements: []Requirement{{ID: "R1", Revision: "2"}, {ID: "R2"}},
		},
		Evidence: []Evidence{
			{ID: "git", Description: "test file changed", Source: "Git", Target: target, CapturedAt: now, RequirementID: "R2"},
			{ID: "agent", Source: "coding agent", Outcome: Passed, Target: target, CapturedAt: now, Reference: "https://example.test/log"},
			{ID: "old", Source: "runner", Outcome: Passed, Observed: true, Target: target, CapturedAt: now, RequirementID: "R1", RequirementRevision: "1"},
			{ID: "dirty", Source: "runner", Outcome: Failed, Observed: true, Target: Target{Kind: WorkingTree, Revision: "current"}, CapturedAt: now},
			{ID: "manual", Source: "reviewer", Outcome: NotRun},
			{ID: "unattributed", Outcome: Passed, Observed: true, Target: target, CapturedAt: now},
		},
	})
	for _, want := range []string{
		"## Title\n\n    A change",
		"## Compatibility\n\n**Unknown / not assessed**",
		"**Observation only** · **Freshness unknown**\n\n    Evidence: git",
		"**Reported pass (unverified)** · **Current revision**\n\n    Evidence: agent",
		"Source: coding agent\n    Captured: 2026-05-01T12:00:00Z",
		"    Reference: https://example.test/log",
		"**Observed pass** · **Stale — review needed**\n\n    Evidence: old",
		"**Observed failure** · **Stale — review needed**\n\n    Evidence: dirty",
		"**Not run** · **Freshness unknown**\n\n    Evidence: manual",
		"**Reported pass (unverified)** · **Current revision**\n\n    Evidence: unattributed",
		"**Unknown** — no verification record for requirement.\n\n    Requirement: R2",
	} {
		if !strings.Contains(draft, want) {
			t.Errorf("missing %q in:\n%s", want, draft)
		}
	}
}

func TestRenderMRPRWindow(t *testing.T) {
	from := time.Date(2026, 5, 1, 13, 0, 0, 0, time.FixedZone("offset", 3600))
	until := from.Add(time.Hour)
	in := DraftInput{
		From: from, Until: until,
		Evidence: []Evidence{
			{ID: "before", CapturedAt: from.Add(-time.Nanosecond), Outcome: Passed},
			{ID: "start", CapturedAt: from},
			{ID: "end", CapturedAt: until, Outcome: Failed},
			{ID: "undated", Outcome: NotRun},
			{ID: "inside", CapturedAt: until.Add(-time.Nanosecond)},
		},
	}
	draft := RenderMRPR(in)
	if draft != RenderMRPR(in) {
		t.Fatal("same input produced a different draft")
	}
	for _, id := range []string{"start", "inside"} {
		if !strings.Contains(draft, "Evidence: "+id+"\n") {
			t.Errorf("missing evidence %s", id)
		}
	}
	for _, id := range []string{"before", "end", "undated"} {
		if strings.Contains(draft, "Evidence: "+id+"\n") {
			t.Errorf("unexpected evidence %s", id)
		}
	}
	if !strings.Contains(draft, "Evidence window: 2026-05-01T12:00:00Z (inclusive) to 2026-05-01T13:00:00Z (exclusive)") ||
		!strings.Contains(draft, "**Unknown** — no verification records") {
		t.Errorf("missing UTC window or unknown verification status:\n%s", draft)
	}
}

func TestRenderMRPRUntrustedContentStaysLiteral(t *testing.T) {
	payload := "```\r\n~~~\r<script>x</script>\u0085[unsafe](javascript:x)\u2028![x](https://example.test/pixel)\u2029https://example.test/\n# @someone\u202E"
	draft := RenderMRPR(DraftInput{
		Summary:  ChangeSummary{Title: payload, References: []string{payload}},
		Evidence: []Evidence{{Source: payload, Reference: payload, Outcome: Outcome(payload)}},
	})
	for _, needle := range []string{"~~~", "<script>", "[unsafe]", "![x]", "https://", "@someone", "```"} {
		found := false
		for _, line := range strings.Split(draft, "\n") {
			if strings.Contains(line, needle) {
				found = true
				if !strings.HasPrefix(line, "    ") {
					t.Errorf("untrusted content escaped the literal block: %q", line)
				}
			}
		}
		if !found {
			t.Errorf("expected payload text %q to remain visible", needle)
		}
	}
	if strings.ContainsAny(draft, "\r\u0085\u2028\u2029\u202E") || !strings.Contains(draft, "**Unknown** · **Freshness unknown**") {
		t.Errorf("unsafe separator, bidi control, or raw outcome leaked:\n%s", draft)
	}
}
