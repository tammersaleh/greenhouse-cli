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
