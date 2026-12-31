package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/0xkhdr/docket/internal/report"
	"github.com/0xkhdr/docket/internal/workspace"
)

func runReport(ctx context.Context, s *workspace.Store, req request, in io.Reader) (any, error) {
	a := req.args
	switch req.command {
	case "report show":
		revision := 0
		if len(a) == 3 {
			var err error
			revision, err = strconv.Atoi(a[2])
			if err != nil || revision < 1 {
				return nil, fmt.Errorf("%w: revision must be positive", errUsage)
			}
		}
		return s.ReadReport(ctx, a[0], a[1], revision)
	case "report save":
		body, err := readMarkdown(a[2], in)
		if err != nil {
			return nil, err
		}
		return s.SaveReport(ctx, a[0], a[1], req.expect, body)
	case "report generate":
		options := workspace.ReportOptions{}
		switch a[1] {
		case workspace.MRPR:
			options.EvidenceIDs = a[2:]
		case workspace.Standup:
			if len(a) != 5 {
				return nil, fmt.Errorf("%w: standup requires FROM UNTIL TIMEZONE", errUsage)
			}
			from, fromErr := time.Parse(time.RFC3339, a[2])
			until, untilErr := time.Parse(time.RFC3339, a[3])
			loc, locErr := time.LoadLocation(a[4])
			if fromErr != nil || untilErr != nil || locErr != nil || a[4] == "" || a[4] == "Local" {
				return nil, fmt.Errorf("%w: use RFC3339 endpoints and an explicit IANA timezone or UTC", errUsage)
			}
			options.Window = report.Window{From: from, Until: until, Location: loc}
		default:
			return nil, workspace.ErrInvalid
		}
		return s.GenerateReport(ctx, a[0], a[1], req.expect, options)
	default:
		return nil, errUsage
	}
}
