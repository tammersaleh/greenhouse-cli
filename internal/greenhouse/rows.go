package greenhouse

import (
	"encoding/json"
	"net/url"
	"strconv"
)

// Output rows. Field order follows SPEC.md; the printer sorts keys after the
// lead keys, so order here is documentation.

// JobRow is one job list row.
type JobRow struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	RequisitionID    string   `json:"requisition_id"`
	Department       string   `json:"department"`
	Location         string   `json:"location"`
	ActiveCandidates int      `json:"active_candidates"`
	NewCandidates    int      `json:"new_candidates"`
	DaysOpen         int      `json:"days_open"`
	IsTemplate       bool     `json:"is_template"`
	ApprovalPending  bool     `json:"approval_pending"`
	Following        bool     `json:"following"`
	JobTags          []string `json:"job_tags"`
	RoleTags         []string `json:"role_tags"`
}

// NewJobRow maps a Job to its row. Nil tag slices become empty arrays so a
// consumer always sees a list.
func NewJobRow(j Job) JobRow {
	return JobRow{
		ID: j.ID, Name: j.Name, RequisitionID: j.RequisitionID, Department: j.DepartmentName,
		Location: j.Location, ActiveCandidates: j.ActiveCandidates, NewCandidates: j.NewCandidates,
		DaysOpen: j.DaysOpen, IsTemplate: j.IsTemplate, ApprovalPending: j.ApprovalPending,
		Following: j.Following, JobTags: nonNil(j.JobTags), RoleTags: nonNil(j.RoleTags),
	}
}

// StageRow is one job pipeline row.
type StageRow struct {
	Input            string `json:"input"`
	JobID            int64  `json:"job_id"`
	Stage            string `json:"stage"`
	Order            int    `json:"order"`
	Count            int    `json:"count"`
	Reviewable       bool   `json:"reviewable"`
	ReviewPermitted  bool   `json:"review_permitted"`
	InterviewStageID *int64 `json:"interview_stage_id,omitempty"`
}

// NewStageRows maps stages_for_pipeline to rows, in server order.
func NewStageRows(input string, jobID int64, stages []Stage) []StageRow {
	rows := make([]StageRow, 0, len(stages))
	for i, s := range stages {
		rows = append(rows, StageRow{
			Input: input, JobID: jobID, Stage: s.Name, Order: i + 1, Count: s.Count,
			Reviewable: s.IsAppReviewable, ReviewPermitted: s.AppReviewPermitted,
			InterviewStageID: interviewStageID(s.AppReviewPath),
		})
	}
	return rows
}

// interviewStageID reads interview_stage_id from an appReviewPath query
// string. Nil when the path is empty, unparsable, or lacks the parameter.
func interviewStageID(path string) *int64 {
	if path == "" {
		return nil
	}
	u, err := url.Parse(path)
	if err != nil {
		return nil
	}
	v := u.Query().Get("interview_stage_id")
	if v == "" {
		return nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil
	}
	return &id
}

// FormRow is one entry of TasksRow.Forms.
type FormRow struct {
	Name  string `json:"name"`
	Stage string `json:"stage"`
	Count int    `json:"count"`
}

// TasksRow is the flattened job tasks row. Offers and Alerts are the raw
// server JSON: their shapes are unverified.
type TasksRow struct {
	Input                    string          `json:"input"`
	JobID                    int64           `json:"job_id"`
	ApplicationReviewCount   int             `json:"application_review_count"`
	HiringManagerReviewCount int             `json:"hiring_manager_review_count"`
	NeedsDecisionAll         int             `json:"needs_decision_all"`
	NeedsDecisionMine        int             `json:"needs_decision_mine"`
	NeedsInterviewAll        int             `json:"needs_interview_all"`
	NeedsInterviewMine       int             `json:"needs_interview_mine"`
	InterviewsToday          int             `json:"interviews_today"`
	ScorecardsDue            int             `json:"scorecards_due"`
	FormsToSend              int             `json:"forms_to_send"`
	Forms                    []FormRow       `json:"forms"`
	TakeHomeToSend           int             `json:"take_home_to_send"`
	TakeHomeToGrade          int             `json:"take_home_to_grade"`
	Offers                   json.RawMessage `json:"offers"`
	Alerts                   json.RawMessage `json:"alerts"`
}

// NewTasksRow flattens pipeline_tasks. Review counts are keyed on
// reviewType, never on display names.
func NewTasksRow(input string, jobID int64, t *PipelineTasksResponse) TasksRow {
	row := TasksRow{
		Input: input, JobID: jobID,
		NeedsDecisionAll:   t.NeedsDecision.AllDecisionCount,
		NeedsDecisionMine:  t.NeedsDecision.MyDecisionCount,
		NeedsInterviewAll:  t.NeedsInterview.AllInterviewCount,
		NeedsInterviewMine: t.NeedsInterview.MyInterviewCount,
		InterviewsToday:    t.InterviewsToday.Count,
		ScorecardsDue:      t.Scorecards.Count,
		FormsToSend:        t.FormsToSend.Count,
		Forms:              make([]FormRow, 0, len(t.FormsToSend.Forms)),
		TakeHomeToSend:     t.TakeHomeTestsToBeSent.Count,
		TakeHomeToGrade:    t.TakeHomeTestsToBeGraded.Count,
		Offers:             rawOrNull(t.Offers),
		Alerts:             rawOrNull(t.Alerts),
	}
	for _, s := range t.ReviewableStages.Stages {
		switch s.ReviewType {
		case "application_review":
			row.ApplicationReviewCount += s.Count
		case "hiring_manager_review":
			row.HiringManagerReviewCount += s.Count
		}
	}
	for _, f := range t.FormsToSend.Forms {
		row.Forms = append(row.Forms, FormRow{Name: f.Name, Stage: f.StageName, Count: f.Count})
	}
	return row
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// rawOrNull keeps json.Marshal from choking on an empty RawMessage.
func rawOrNull(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage("null")
	}
	return r
}
