package report

import "strings"

// RenderDocketExport renders the current human-readable documents as literal
// text. It is a sharing format, not a substitute for a workspace backup.
func RenderDocketExport(title, id, stage string, archived bool, note, spec string) string {
	var out strings.Builder
	out.WriteString("# Docket export\n\n")
	literal(&out, field("Title", title), field("Docket ID", id), field("Stage", stage))
	if archived {
		out.WriteString("\nArchived Docket.\n")
	}
	out.WriteString("\nThis export contains current documents only, not workspace history.\n\n")
	section(&out, "Note", note)
	section(&out, "Specification", spec)
	return out.String()
}
