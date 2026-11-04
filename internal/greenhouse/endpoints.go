package greenhouse

import (
	"fmt"
	"net/url"
	"strconv"
)

// JobListPath is the jobs list for one status filter and page. showing is
// one of open, closed, all, draft; page 1 omits the parameter so the request
// matches what the browser sends.
func JobListPath(showing string, page int) string {
	q := url.Values{}
	q.Set("showing", showing)
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	return "/alljobs/list?" + q.Encode()
}

// StagesForPipelinePath is the per-stage counts of a job's pipeline.
func StagesForPipelinePath(jobID int64) string {
	return fmt.Sprintf("/sdash/%d/stages_for_pipeline", jobID)
}

// PipelineTasksPath is the job dashboard's task summary.
func PipelineTasksPath(jobID int64) string {
	return fmt.Sprintf("/sdash/%d/pipeline_tasks", jobID)
}

// CandidateListPath is the server-rendered candidate table of one job:
// 30 rows per page, filtered by stage_status_id and, when stage is not
// empty, by stage display name. Page 1 omits the page parameter.
func CandidateListPath(jobID, stageStatusID int64, stage string, page int) string {
	q := url.Values{}
	q.Set("hiring_plan_id", strconv.FormatInt(jobID, 10))
	q.Set("stage_status_id", strconv.FormatInt(stageStatusID, 10))
	q.Set("type", "all")
	if stage != "" {
		q.Set("in_stages", stage)
	}
	q.Set("sort", "last_activity desc")
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	return fmt.Sprintf("/plans/%d/candidates?%s", jobID, q.Encode())
}

// ReviewQueuePath turns a pipeline_tasks reviewPath into the request path
// for the ApplicationReview.Wrapper page, keeping its query string as the
// server wrote it. An absolute URL is reduced to path and query.
func ReviewQueuePath(reviewPath string) (string, error) {
	p, err := ServerPath(reviewPath)
	if err != nil {
		return "", fmt.Errorf("reviewPath %w", err)
	}
	return p, nil
}

// AlertsPath is the profile page's alert strip for one application: dwell
// time and Greenhouse's duplicate-person flags. Under /people, not under
// /applications/review/app_review (that form 404s; 2026-10-15).
func AlertsPath(personID, appID int64) string {
	return fmt.Sprintf("/people/%d/applications/%d/redesign/alerts", personID, appID)
}

// MergeModalPath is the merge dialog's data for one application: the two
// person ids Greenhouse suggests merging.
func MergeModalPath(personID, appID int64) string {
	return fmt.Sprintf("/people/%d/applications/%d/redesign/merge_modal", personID, appID)
}

// TrackingLinkModalPath is the "Get a Tracking Link" modal fragment for one
// job post: the form that tracking-link sources reads and the modal_path
// the Job Posts page puts on external posts.
func TrackingLinkModalPath(postID int64) string {
	return fmt.Sprintf("/sourcing/tracking_links/new?greenhouse_job_application_id=%d", postID)
}
