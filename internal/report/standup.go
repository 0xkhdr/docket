package report

import (
	"errors"
	"sort"
	"time"
)

type Window struct {
	From, Until time.Time // From inclusive, Until exclusive.
	Location    *time.Location
}

type Activity struct {
	At          time.Time
	Description string
}

type StandupInput struct {
	Window   Window
	Activity []Activity
	// Blockers and NextAction are caller-supplied as of the report, not
	// historical events to be filtered by Window. Missing means unknown.
	Blockers   []string
	NextAction string
}

// RenderStandup orders dated activity chronologically, preserving caller order
// for ties. Undated activity cannot be assigned to the window.
func RenderStandup(in StandupInput) (string, error) {
	w := in.Window
	if w.Location == nil || w.From.IsZero() || w.Until.IsZero() || !w.From.Before(w.Until) {
		return "", errors.New("standup requires a timezone and a nonempty [from, until) window")
	}
	var m markdown
	m.line("# Standup draft")
	m.section("Reporting window")
	m.field("Timezone", w.Location.String())
	m.timestamp("From (inclusive)", w.From.In(w.Location))
	m.timestamp("Until (exclusive)", w.Until.In(w.Location))
	m.line("")

	m.section("Recorded activity")
	var selected []Activity
	for _, a := range in.Activity {
		if !a.At.IsZero() && !a.At.Before(w.From) && a.At.Before(w.Until) {
			selected = append(selected, a)
		}
	}
	sort.SliceStable(selected, func(i, j int) bool { return selected[i].At.Before(selected[j].At) })
	if len(selected) == 0 {
		m.line("Unknown — no dated activity supplied in this window.")
	}
	for _, a := range selected {
		m.timestamp("Recorded at", a.At.In(w.Location))
		m.field("Activity", a.Description)
		m.line("")
	}

	m.section("Blockers")
	if len(in.Blockers) == 0 {
		m.line("Unknown — no blocker information supplied.")
	}
	for _, blocker := range in.Blockers {
		m.field("Blocker", blocker)
	}
	if len(in.Blockers) > 0 {
		m.line("")
	}
	m.section("Next action")
	m.field("Next action", in.NextAction)
	return m.String(), nil
}
