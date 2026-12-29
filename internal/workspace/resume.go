package workspace

import (
	"context"
	"errors"
)

type Activity struct {
	Sequence   int64  `json:"sequence"`
	Action     string `json:"action"`
	Target     string `json:"target"`
	OccurredAt string `json:"occurred_at"`
}

func (s *Store) Activity(ctx context.Context, docketID string) ([]Activity, error) {
	if _, err := s.Show(ctx, docketID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT sequence, action, target, occurred_at FROM activity
WHERE target = ?1 OR target IN (
    SELECT id FROM decisions WHERE docket_id = ?1
    UNION ALL SELECT id FROM requirements WHERE docket_id = ?1
    UNION ALL SELECT id FROM findings WHERE docket_id = ?1
    UNION ALL SELECT id FROM questions WHERE docket_id = ?1
    UNION ALL SELECT id FROM plan_steps WHERE docket_id = ?1
    UNION ALL SELECT id FROM evidence WHERE docket_id = ?1
)
ORDER BY sequence DESC LIMIT 50`, docketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []Activity{}
	for rows.Next() {
		var e Activity
		if err := rows.Scan(&e.Sequence, &e.Action, &e.Target, &e.OccurredAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

type NextAction struct {
	Kind     string `json:"kind"`
	RecordID string `json:"record_id"`
}

type ResumeSummary struct {
	GitLink           *GitLink      `json:"git_link,omitempty"`
	Docket            Docket        `json:"docket"`
	OpenQuestions     []Question    `json:"open_questions"`
	BlockedSteps      []PlanStep    `json:"blocked_steps"`
	RemainingSteps    []PlanStep    `json:"remaining_steps"`
	NeedsVerification []Requirement `json:"needs_verification"`
	AcceptedDecisions []Decision    `json:"accepted_decisions"`
	RecentActivity    []Activity    `json:"recent_activity"`
	NextAction        *NextAction   `json:"next_action"`
}

// Resume summarizes recorded local state. It never treats a completed step as
// verification, or invents a next action when there is no recorded work.
func (s *Store) Resume(ctx context.Context, docketID string) (ResumeSummary, error) {
	d, err := s.Show(ctx, docketID)
	if err != nil {
		return ResumeSummary{}, err
	}
	r := ResumeSummary{
		Docket: d, OpenQuestions: []Question{}, BlockedSteps: []PlanStep{},
		RemainingSteps: []PlanStep{}, NeedsVerification: []Requirement{}, AcceptedDecisions: []Decision{},
	}
	link, err := s.GetGitLink(ctx, d.ProjectID, docketID)
	if err == nil {
		r.GitLink = &link
	} else if !errors.Is(err, ErrNotFound) {
		return ResumeSummary{}, err
	}
	questions, err := s.ListQuestions(ctx, docketID)
	if err != nil {
		return ResumeSummary{}, err
	}
	for _, q := range questions {
		if q.Status == QuestionOpen {
			r.OpenQuestions = append(r.OpenQuestions, q)
		}
	}
	steps, err := s.ListPlanSteps(ctx, docketID)
	if err != nil {
		return ResumeSummary{}, err
	}
	for _, step := range steps {
		switch step.Status {
		case PlanStepBlocked:
			r.BlockedSteps = append(r.BlockedSteps, step)
		case PlanStepTodo, PlanStepInProgress:
			r.RemainingSteps = append(r.RemainingSteps, step)
		}
	}
	requirements, err := s.ListRequirements(ctx, docketID)
	if err != nil {
		return ResumeSummary{}, err
	}
	for _, req := range requirements {
		if req.Status == RequirementAddressed || req.ReviewNeeded {
			r.NeedsVerification = append(r.NeedsVerification, req)
		}
	}
	decisions, err := s.ListDecisions(ctx, docketID)
	if err != nil {
		return ResumeSummary{}, err
	}
	for _, d := range decisions {
		if d.Status == DecisionAccepted {
			r.AcceptedDecisions = append(r.AcceptedDecisions, d)
		}
	}
	r.RecentActivity, err = s.Activity(ctx, docketID)
	if err != nil {
		return ResumeSummary{}, err
	}
	switch {
	case len(r.BlockedSteps) > 0:
		r.NextAction = &NextAction{"review_blocker", r.BlockedSteps[0].ID}
	case len(r.OpenQuestions) > 0:
		r.NextAction = &NextAction{"answer_question", r.OpenQuestions[0].ID}
	case len(r.RemainingSteps) > 0:
		r.NextAction = &NextAction{"continue_plan", r.RemainingSteps[0].ID}
	case len(r.NeedsVerification) > 0:
		r.NextAction = &NextAction{"review_requirement", r.NeedsVerification[0].ID}
	}
	return r, nil
}
