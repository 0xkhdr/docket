package report

import "strings"

type StandupInput struct {
	Title, Period                    string
	RecordedActivity, Blockers, Next []string
}

// RenderStandup reports recorded workflow activity, not inferred code progress.
func RenderStandup(in StandupInput) string {
	var b strings.Builder
	b.WriteString("# Standup draft\n\n")
	literal(&b, in.Title, in.Period)
	b.WriteString("\n## Recorded activity\n\n")
	if len(in.RecordedActivity) == 0 {
		b.WriteString("No activity recorded in this period.\n")
	} else {
		literal(&b, in.RecordedActivity...)
	}
	b.WriteString("\n## Current blockers\n\n")
	if len(in.Blockers) == 0 {
		b.WriteString("None recorded.\n")
	} else {
		literal(&b, in.Blockers...)
	}
	b.WriteString("\n## Suggested next action\n\n")
	if len(in.Next) == 0 {
		b.WriteString("None recorded.\n")
	} else {
		literal(&b, in.Next...)
	}
	b.WriteString("\nActivity records do not establish that tests ran or passed.\n")
	return b.String()
}
