// Package report renders local Markdown drafts from caller-supplied records.
// It neither collects evidence nor verifies any claims in the inputs.
package report

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// markdown keeps caller text in indented code blocks. Quoting makes each value
// one physical line and exposes control characters and malformed UTF-8.
type markdown struct{ strings.Builder }

func (m *markdown) section(title string) {
	fmt.Fprintf(m, "## %s\n\n", title)
}

func (m *markdown) field(label, value string) {
	if strings.TrimSpace(value) == "" {
		fmt.Fprintf(m, "    %s: Unknown\n", label)
		return
	}
	fmt.Fprintf(m, "    %s: %s\n", label, strconv.Quote(value))
}

func (m *markdown) line(text string) {
	m.WriteString(text + "\n\n")
}

func present(value string) bool { return strings.TrimSpace(value) != "" }

func (m *markdown) timestamp(label string, t time.Time) {
	if t.IsZero() {
		m.field(label, "")
		return
	}
	m.field(label, t.Format(time.RFC3339Nano))
}
