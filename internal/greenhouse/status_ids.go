package greenhouse

// Tenant status ids. These are tenant configuration for app6.greenhouse.io,
// not Greenhouse constants; every value was read off the live UI on
// 2026-10-08 (see SPEC.md "Tenant constants"). Re-verify against the source
// named in the comment when a filter starts returning nothing.
const (
	// StageStatusActive filters candidate lists to active applications.
	// Source: nav and dashboard links.
	StageStatusActive int64 = 4000005006
	// StageStatusRejected filters to rejected applications.
	// Source: job dashboard counts.rejected.path.
	StageStatusRejected int64 = 4000000006
	// StageStatusHired filters to hired applications.
	// Source: job dashboard hired.path.
	StageStatusHired int64 = 4000003006

	// InterviewStatusToSchedule: interviews awaiting scheduling.
	// Source: pipeline_tasks.needsInterview paths.
	InterviewStatusToSchedule int64 = 4000001006
	// InterviewStatusScheduled: interviews on the calendar.
	// Source: tasks widget "Upcoming Interviews Today".
	InterviewStatusScheduled int64 = 4000002006
	// InterviewStatusScorecardsDue: interviews held, scorecard outstanding.
	// Source: tasks widget "Scorecards Due".
	InterviewStatusScorecardsDue int64 = 4000007006
	// InterviewStatusTakeHomeToSend: take-home tests not yet sent.
	// Source: tasks widget.
	InterviewStatusTakeHomeToSend int64 = 4000004006
	// InterviewStatusTakeHomeToGrade: take-home tests awaiting grading.
	// Source: tasks widget.
	InterviewStatusTakeHomeToGrade int64 = 4000005006
)

// StageStatusIDs maps the --status flag values of candidate list to
// stage_status_id.
var StageStatusIDs = map[string]int64{
	"active":   StageStatusActive,
	"rejected": StageStatusRejected,
	"hired":    StageStatusHired,
}
