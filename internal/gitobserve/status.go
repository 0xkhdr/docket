package gitobserve

import (
	"errors"
	"strings"
)

var errStatus = errors.New("invalid Git porcelain v2 status")

func parseStatus(raw string, o *Observation) error {
	next := func() (string, bool) {
		record, rest, ok := strings.Cut(raw, "\x00")
		raw = rest
		return record, ok && record != ""
	}
	var head, branch bool
	for raw != "" {
		record, ok := next()
		if !ok {
			return errStatus
		}
		switch {
		case strings.HasPrefix(record, "# branch.oid "):
			if head {
				return errStatus
			}
			head = true
			oid := strings.TrimPrefix(record, "# branch.oid ")
			if oid != "(initial)" {
				if (len(oid) != 40 && len(oid) != 64) || strings.Trim(oid, "0123456789abcdef") != "" {
					return errStatus
				}
				o.HEAD = oid
			}
		case strings.HasPrefix(record, "# branch.head "):
			if branch {
				return errStatus
			}
			branch = true
			o.Branch = strings.TrimPrefix(record, "# branch.head ")
		case strings.HasPrefix(record, "# "):
			// Porcelain v2 permits new optional headers.
		default:
			var change Change
			switch record[0] {
			case '?':
				if len(record) < 3 || record[1] != ' ' {
					return errStatus
				}
				change = Change{XY: "??", Path: record[2:]}
			case '1', '2', 'u':
				fields := 9
				if record[0] == '2' {
					fields = 10
				} else if record[0] == 'u' {
					fields = 11
				}
				parts := strings.SplitN(record, " ", fields)
				if len(parts) != fields || len(parts[0]) != 1 || len(parts[1]) != 2 || parts[fields-1] == "" {
					return errStatus
				}
				change = Change{XY: parts[1], Path: parts[fields-1]}
				if record[0] == '2' {
					change.OriginalPath, ok = next()
					if !ok {
						return errStatus
					}
				}
			default:
				return errStatus
			}
			o.Changes = append(o.Changes, change)
		}
	}
	if !head || !branch || o.Branch == "" {
		return errStatus
	}
	return nil
}

// addGitlinkChanges consumes parent-only raw cached diff records. They have
// one path each because rename detection is disabled for this supplement.
func addGitlinkChanges(raw string, o *Observation) error {
	staged := make(map[string]bool, len(o.Changes))
	for _, change := range o.Changes {
		if change.XY[0] != '.' && change.XY != "??" {
			staged[change.Path] = true
			if change.OriginalPath != "" {
				staged[change.OriginalPath] = true
			}
		}
	}
	for raw != "" {
		meta, rest, headerOK := strings.Cut(raw, "\x00")
		name, rest, pathOK := strings.Cut(rest, "\x00")
		fields := strings.Split(meta, " ")
		if !headerOK || !pathOK || name == "" || len(fields) != 5 ||
			!strings.HasPrefix(fields[0], ":") || len(fields[4]) != 1 {
			return errors.New("invalid Git cached raw diff")
		}
		raw = rest
		if (fields[0] == ":160000" || fields[1] == "160000") && !staged[name] {
			o.Changes = append(o.Changes, Change{XY: fields[4] + ".", Path: name})
		}
	}
	return nil
}
