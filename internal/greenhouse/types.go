package greenhouse

// Decoded shapes of the JSON endpoints, as served on 2026-10-08. Fields the
// CLI never emits (paths, hrefs) are left out.

// JobListResponse is GET /alljobs/list.
type JobListResponse struct {
	Status     string `json:"status"`
	TotalCount int    `json:"total_count"`
	Jobs       []Job  `json:"jobs"`
}

// Job is one entry of /alljobs/list.
type Job struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	RequisitionID    string   `json:"requisition_id"`
	DepartmentName   string   `json:"department_name"`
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

// StagesResponse is GET /sdash/<job>/stages_for_pipeline.
type StagesResponse struct {
	Status string  `json:"status"`
	Stages []Stage `json:"stages"`
}

// Stage is one pipeline stage with its active count.
type Stage struct {
	Name               string `json:"name"`
	Count              int    `json:"count"`
	Path               string `json:"path"`
	IsAppReviewable    bool   `json:"isAppReviewable"`
	AppReviewPermitted bool   `json:"appReviewPermitted"`
	AppReviewPath      string `json:"appReviewPath"`
}

// PipelineTasksResponse is GET /sdash/<job>/pipeline_tasks. Only counts
// are decoded from offers and alerts: their item shapes were not verified
// during discovery and may carry candidate data.
type PipelineTasksResponse struct {
	Alerts struct {
		TotalCount int `json:"totalCount"`
	} `json:"alerts"`
	ReviewableStages struct {
		Stages []ReviewableStage `json:"stages"`
	} `json:"reviewableStages"`
	NeedsDecision struct {
		AllDecisionCount int `json:"allDecisionCount"`
		MyDecisionCount  int `json:"myDecisionCount"`
	} `json:"needsDecision"`
	FormsToSend struct {
		Forms []Form `json:"forms"`
		Count int    `json:"count"`
	} `json:"formsToSend"`
	NeedsInterview struct {
		AllInterviewCount int `json:"allInterviewCount"`
		MyInterviewCount  int `json:"myInterviewCount"`
	} `json:"needsInterview"`
	InterviewsToday struct {
		Count int `json:"count"`
	} `json:"interviewsToday"`
	Scorecards struct {
		Count int `json:"count"`
	} `json:"scorecards"`
	TakeHomeTestsToBeSent struct {
		Count int `json:"count"`
	} `json:"takeHomeTestsToBeSent"`
	TakeHomeTestsToBeGraded struct {
		Count int `json:"count"`
	} `json:"takeHomeTestsToBeGraded"`
	Offers struct {
		Count *int `json:"count"`
	} `json:"offers"`
}

// ReviewableStage is one entry of pipeline_tasks.reviewableStages.stages.
type ReviewableStage struct {
	Count              int    `json:"count"`
	Priority           int    `json:"priority"`
	ReviewType         string `json:"reviewType"`
	ReviewPath         string `json:"reviewPath"`
	AppReviewPermitted bool   `json:"appReviewPermitted"`
}

// Form is one entry of pipeline_tasks.formsToSend.forms.
type Form struct {
	Name      string `json:"name"`
	ID        int64  `json:"id"`
	StageName string `json:"stage_name"`
	Count     int    `json:"count"`
}

// ReviewWrapperClass is the react-rails component carrying the review queue.
const ReviewWrapperClass = "ApplicationReview.Wrapper"

// ReviewWrapperProps is the subset of ApplicationReview.Wrapper props the CLI
// reads. Applications is a pointer so a page that lacks the key is a
// ParseError, never an empty queue; an empty queue is []. The props also
// carry totalApplicationsWithFilter and totalApplicationsWithoutFilter, but
// live they are JSON strings and read "0" with five entries queued, so the
// CLI ignores them and counts applications instead.
type ReviewWrapperProps struct {
	Applications *[]ReviewApplication `json:"applications"`
}

// ReviewApplication is one applications[] entry: {id, person_id, url}, with
// url = /applications/review/app_review/<id>. url is not read. Pointers so
// an absent field is distinguishable from zero.
type ReviewApplication struct {
	ID       *int64 `json:"id"`
	PersonID *int64 `json:"person_id"`
}
