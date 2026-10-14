package greenhouse

import (
	"fmt"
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
	// URL is built by the CLI from --api-url (PageURL), never from the
	// server's href, and is the one URL exempt from the no-URLs rule.
	URL string `json:"url"`
}

// NewJobRow maps a Job to its row. Nil tag slices become empty arrays so a
// consumer always sees a list.
func NewJobRow(j Job, pages PageURL) JobRow {
	return JobRow{
		ID: j.ID, Name: j.Name, RequisitionID: j.RequisitionID, Department: j.DepartmentName,
		Location: j.Location, ActiveCandidates: j.ActiveCandidates, NewCandidates: j.NewCandidates,
		DaysOpen: j.DaysOpen, IsTemplate: j.IsTemplate, ApprovalPending: j.ApprovalPending,
		Following: j.Following, JobTags: nonNil(j.JobTags), RoleTags: nonNil(j.RoleTags),
		URL: pages.Job(j.ID),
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
		})
		if s.IsAppReviewable {
			rows[i].InterviewStageID = interviewStageID(s.AppReviewPath)
		}
	}
	return rows
}

// interviewStageID reads interview_stage_id from an appReviewPath query
// string. Nil when the path is empty, unparsable, or lacks the parameter.
// Only reviewable stages carry one (SPEC.md).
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

// TasksRow is the flattened job tasks row. OffersCount is nil when the
// server's offers object carries no count.
type TasksRow struct {
	Input                    string    `json:"input"`
	JobID                    int64     `json:"job_id"`
	ApplicationReviewCount   int       `json:"application_review_count"`
	HiringManagerReviewCount int       `json:"hiring_manager_review_count"`
	NeedsDecisionAll         int       `json:"needs_decision_all"`
	NeedsDecisionMine        int       `json:"needs_decision_mine"`
	NeedsInterviewAll        int       `json:"needs_interview_all"`
	NeedsInterviewMine       int       `json:"needs_interview_mine"`
	InterviewsToday          int       `json:"interviews_today"`
	ScorecardsDue            int       `json:"scorecards_due"`
	FormsToSend              int       `json:"forms_to_send"`
	Forms                    []FormRow `json:"forms"`
	TakeHomeToSend           int       `json:"take_home_to_send"`
	TakeHomeToGrade          int       `json:"take_home_to_grade"`
	OffersCount              *int      `json:"offers_count"`
	AlertsCount              int       `json:"alerts_count"`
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
		OffersCount:        t.Offers.Count,
		AlertsCount:        t.Alerts.TotalCount,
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

// CandidateRow is one candidate list row.
type CandidateRow struct {
	JobID               int64  `json:"job_id"`
	PersonID            int64  `json:"person_id"`
	ApplicationID       int64  `json:"application_id"`
	InterviewStageID    *int64 `json:"interview_stage_id,omitempty"`
	Name                string `json:"name"`
	Company             string `json:"company"`
	Stage               string `json:"stage"`
	StatusText          string `json:"status_text"`
	// URL is built by the CLI from --api-url (PageURL) and the ids, never
	// copied from the row's href.
	URL string `json:"url"`
}

// NewCandidateRows maps parsed table rows to output rows.
func NewCandidateRows(jobID int64, cs []Candidate, pages PageURL) []CandidateRow {
	rows := make([]CandidateRow, 0, len(cs))
	for _, c := range cs {
		rows = append(rows, CandidateRow{
			JobID: jobID, PersonID: c.PersonID, ApplicationID: c.ApplicationID,
			InterviewStageID: c.InterviewStageID, Name: c.Name,
			Company: c.Company, Stage: c.Stage, StatusText: c.StatusText,
			URL: pages.Application(c.PersonID, c.ApplicationID),
		})
	}
	return rows
}

// ReviewRow is one review queue row.
type ReviewRow struct {
	JobID         int64  `json:"job_id"`
	ReviewType    string `json:"review_type"`
	ApplicationID int64  `json:"application_id"`
	PersonID      int64  `json:"person_id"`
	Position      int    `json:"position"`
	Total         int    `json:"total"`
	// URL is built by the CLI from --api-url (PageURL) and the ids;
	// applications[].url is never read. A missing id or person_id is a
	// ParseError before any row exists, so a zero id never reaches it.
	URL string `json:"url"`
}

// NewReviewRows maps the Wrapper props to rows. Props without an
// applications key are a ParseError; [] is an empty queue. An entry
// without id or person_id is a ParseError. total is the number of entries,
// since the props' totals are unreliable (see ReviewWrapperProps).
func NewReviewRows(jobID int64, reviewType string, props *ReviewWrapperProps, pages PageURL) ([]ReviewRow, error) {
	if props.Applications == nil {
		return nil, &ParseError{What: ReviewWrapperClass + " props lack applications"}
	}
	apps := *props.Applications
	rows := make([]ReviewRow, 0, len(apps))
	for i, app := range apps {
		if app.ID == nil {
			return nil, &ParseError{What: fmt.Sprintf("%s applications[%d] lacks id", ReviewWrapperClass, i)}
		}
		if app.PersonID == nil {
			return nil, &ParseError{What: fmt.Sprintf("%s applications[%d] lacks person_id", ReviewWrapperClass, i)}
		}
		rows = append(rows, ReviewRow{
			JobID: jobID, ReviewType: reviewType, ApplicationID: *app.ID, PersonID: *app.PersonID,
			Position: i + 1, Total: len(apps), URL: pages.Application(*app.PersonID, *app.ID),
		})
	}
	return rows, nil
}
