package greenhouse

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestNewStageRowsInterviewStageID(t *testing.T) {
	tests := []struct {
		name string
		path string
		want *int64
	}{
		{"reviewable stage", "/applications/review/app_review?hiring_plan_id=1&interview_stage_id=7423550006", ptr(7423550006)},
		{"no path", "", nil},
		{"path without parameter", "/applications/review/app_review?hiring_plan_id=1", nil},
		{"non-numeric parameter", "/x?interview_stage_id=abc", nil},
		{"unparsable path", "::bad", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows := NewStageRows("1", 1, []Stage{{Name: "S", IsAppReviewable: true, AppReviewPath: tt.path}})
			got := rows[0].InterviewStageID
			switch {
			case tt.want == nil && got != nil:
				t.Fatalf("got %d want nil", *got)
			case tt.want != nil && (got == nil || *got != *tt.want):
				t.Fatalf("got %v want %d", got, *tt.want)
			}
		})
	}
}

func TestNewStageRowsNonReviewableIgnoresPath(t *testing.T) {
	rows := NewStageRows("1", 1, []Stage{{Name: "S", IsAppReviewable: false, AppReviewPath: "/x?interview_stage_id=5"}})
	if rows[0].InterviewStageID != nil {
		t.Fatalf("non-reviewable stage must not carry interview_stage_id: %d", *rows[0].InterviewStageID)
	}
}

func TestNewStageRowsOrder(t *testing.T) {
	rows := NewStageRows("9", 9, []Stage{{Name: "A", Count: 2, IsAppReviewable: true, AppReviewPermitted: true}, {Name: "B", Count: 0}})
	if len(rows) != 2 || rows[0].Order != 1 || rows[1].Order != 2 {
		t.Fatalf("orders: %+v", rows)
	}
	if rows[0].Input != "9" || rows[0].JobID != 9 || rows[0].Stage != "A" || rows[0].Count != 2 || !rows[0].Reviewable || !rows[0].ReviewPermitted {
		t.Fatalf("row 0: %+v", rows[0])
	}
	b, _ := json.Marshal(rows[1])
	if string(b) != `{"input":"9","job_id":9,"stage":"B","order":2,"count":0,"reviewable":false,"review_permitted":false}` {
		t.Fatalf("row 1 json: %s", b)
	}
}

func TestNewJobRowEmptyTags(t *testing.T) {
	b, _ := json.Marshal(NewJobRow(Job{ID: 1, Name: "Example Engineer"}, testPageURL))
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["job_tags"].([]any); !ok {
		t.Fatalf("job_tags not an array: %v", m["job_tags"])
	}
	if _, ok := m["role_tags"].([]any); !ok {
		t.Fatalf("role_tags not an array: %v", m["role_tags"])
	}
	if m["department"] != "" {
		t.Fatalf("department: %v", m["department"])
	}
	if m["url"] != "https://gh.example/sdash/1" {
		t.Fatalf("url: %v", m["url"])
	}
}

func TestNewCandidateRows(t *testing.T) {
	stage := int64(8001)
	rows := NewCandidateRows(4563558006, []Candidate{
		{PersonID: 1001, ApplicationID: 2001, InterviewStageID: &stage, Name: "Alice Adams", Company: "Example Corp", Stage: "Application Review", StatusText: "Awaiting review"},
		{PersonID: 1002, ApplicationID: 2002, Name: "Bob Brown", Stage: "Offer"},
	}, testPageURL)
	want := `[{"job_id":4563558006,"person_id":1001,"application_id":2001,"interview_stage_id":8001,"name":"Alice Adams","company":"Example Corp","stage":"Application Review","status_text":"Awaiting review","url":"https://gh.example/people/1001?application_id=2001"},` +
		`{"job_id":4563558006,"person_id":1002,"application_id":2002,"name":"Bob Brown","company":"","stage":"Offer","status_text":"","url":"https://gh.example/people/1002?application_id=2002"}]`
	if got := string(mustJSON(rows)); got != want {
		t.Fatalf("rows:\n got %s\nwant %s", got, want)
	}
}

func TestNewTasksRow(t *testing.T) {
	var resp PipelineTasksResponse
	err := json.Unmarshal([]byte(`{
	  "alerts":{"alerts":[],"totalCount":0,"viewAllPath":"/x"},
	  "reviewableStages":{"stages":[
	    {"count":5,"priority":1,"reviewType":"application_review","reviewPath":"/r1","appReviewPermitted":true},
	    {"count":2,"priority":2,"reviewType":"hiring_manager_review","reviewPath":"/r2","appReviewPermitted":true},
	    {"count":9,"priority":3,"reviewType":"unknown_future_type","reviewPath":"/r3","appReviewPermitted":false}]},
	  "needsDecision":{"allDecisionCount":3,"allDecisionPath":"/d","myDecisionCount":1,"myDecisionPath":"/d?me"},
	  "formsToSend":{"forms":[{"name":"Example Form","id":7,"stage_name":"Offer","count":2}],"count":2},
	  "needsInterview":{"allInterviewCount":4,"allInterviewPath":"/i","myInterviewCount":2,"myInterviewPath":"/i?me"},
	  "interviewsToday":{"count":1,"interviews":[],"viewAllPath":"/t"},
	  "scorecards":{"count":6,"scorecards":[],"allScorecardsPath":"/s"},
	  "takeHomeTestsToBeSent":{"label":"x","count":1,"viewAllPath":"/a"},
	  "takeHomeTestsToBeGraded":{"label":"y","count":0,"viewAllPath":"/b"},
	  "offers":{"count":1,"something":"unverified"}
	}`), &resp)
	if err != nil {
		t.Fatal(err)
	}
	row := NewTasksRow("4", 4, &resp)
	want := TasksRow{
		Input: "4", JobID: 4, ApplicationReviewCount: 5, HiringManagerReviewCount: 2,
		NeedsDecisionAll: 3, NeedsDecisionMine: 1, NeedsInterviewAll: 4, NeedsInterviewMine: 2,
		InterviewsToday: 1, ScorecardsDue: 6, FormsToSend: 2,
		Forms:          []FormRow{{Name: "Example Form", Stage: "Offer", Count: 2}},
		TakeHomeToSend: 1, TakeHomeToGrade: 0, OffersCount: ptrInt(1), AlertsCount: 0,
	}
	gotJSON, _ := json.Marshal(row)
	var got map[string]any
	if err := json.Unmarshal(gotJSON, &got); err != nil {
		t.Fatal(err)
	}
	wantJSON, _ := json.Marshal(want)
	var wantM map[string]any
	_ = json.Unmarshal(wantJSON, &wantM)
	for k, v := range wantM {
		if string(mustJSON(got[k])) != string(mustJSON(v)) {
			t.Errorf("%s: got %s want %s", k, mustJSON(got[k]), mustJSON(v))
		}
	}
	for _, k := range []string{"offers", "alerts", "something"} {
		if _, ok := got[k]; ok {
			t.Errorf("raw %s leaked into the row", k)
		}
	}
}

func TestNewTasksRowEmptyResponse(t *testing.T) {
	b, err := json.Marshal(NewTasksRow("1", 1, &PipelineTasksResponse{}))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if v, ok := m["offers_count"]; !ok || v != nil {
		t.Fatalf("offers without a count should be null: %s", b)
	}
	if m["alerts_count"] != float64(0) {
		t.Fatalf("alerts_count: %s", b)
	}
	if _, ok := m["forms"].([]any); !ok {
		t.Fatalf("forms should be an empty array: %s", b)
	}
}

func TestEndpoints(t *testing.T) {
	if got := JobListPath("open", 1); got != "/alljobs/list?showing=open" {
		t.Fatal(got)
	}
	if got := JobListPath("closed", 3); got != "/alljobs/list?page=3&showing=closed" {
		t.Fatal(got)
	}
	if got := StagesForPipelinePath(42); got != "/sdash/42/stages_for_pipeline" {
		t.Fatal(got)
	}
	if got := PipelineTasksPath(42); got != "/sdash/42/pipeline_tasks" {
		t.Fatal(got)
	}
}

func TestCandidateAndReviewEndpoints(t *testing.T) {
	for _, tt := range []struct{ got, want string }{
		{CandidateListPath(4563558006, StageStatusActive, "", 1), "/plans/4563558006/candidates?hiring_plan_id=4563558006&sort=last_activity+desc&stage_status_id=4000005006&type=all"},
		{CandidateListPath(4563558006, StageStatusRejected, "Hiring Manager Review", 3), "/plans/4563558006/candidates?hiring_plan_id=4563558006&in_stages=Hiring+Manager+Review&page=3&sort=last_activity+desc&stage_status_id=4000000006&type=all"},
	} {
		if tt.got != tt.want {
			t.Errorf("got  %s\nwant %s", tt.got, tt.want)
		}
	}
	for _, tt := range []struct {
		in, want string
		wantErr  bool
	}{
		{"/applications/review/app_review?hiring_plan_id=1&interview_stage_id=2", "/applications/review/app_review?hiring_plan_id=1&interview_stage_id=2", false},
		{"https://example.test/applications/review/app_review?a=1", "/applications/review/app_review?a=1", false},
		{"/applications/review/app_review", "/applications/review/app_review", false},
		{"", "", true},
		{"?only=query", "", true},
	} {
		got, err := ReviewQueuePath(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ReviewQueuePath(%q) = %q, %v; want %q, err=%v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestNewReviewRows(t *testing.T) {
	var props ReviewWrapperProps
	if err := json.Unmarshal([]byte(`{"applications":[
	 {"id":2001,"person_id":1001,"url":"/applications/review/app_review/2001"},
	 {"id":2002,"person_id":1002,"url":"/applications/review/app_review/2002"},
	 {"id":2003,"person_id":1003,"url":"/applications/review/app_review/2003"}],
	 "totalApplicationsWithFilter":"0","totalApplicationsWithoutFilter":"0","isFilteredView":false}`), &props); err != nil {
		t.Fatal(err)
	}
	rows, err := NewReviewRows(7, "application_review", &props, testPageURL)
	if err != nil {
		t.Fatal(err)
	}
	want := []ReviewRow{
		{JobID: 7, ReviewType: "application_review", ApplicationID: 2001, PersonID: 1001, Position: 1, Total: 3, URL: "https://gh.example/people/1001?application_id=2001"},
		{JobID: 7, ReviewType: "application_review", ApplicationID: 2002, PersonID: 1002, Position: 2, Total: 3, URL: "https://gh.example/people/1002?application_id=2002"},
		{JobID: 7, ReviewType: "application_review", ApplicationID: 2003, PersonID: 1003, Position: 3, Total: 3, URL: "https://gh.example/people/1003?application_id=2003"},
	}
	if string(mustJSON(rows)) != string(mustJSON(want)) {
		t.Fatalf("rows:\n got %s\nwant %s", mustJSON(rows), mustJSON(want))
	}
}

func TestNewReviewRowsEmptyQueue(t *testing.T) {
	for _, in := range []string{
		`{"applications":[],"totalApplicationsWithFilter":"0","totalApplicationsWithoutFilter":"0"}`,
		`{"applications":[]}`,
	} {
		var props ReviewWrapperProps
		if err := json.Unmarshal([]byte(in), &props); err != nil {
			t.Fatal(err)
		}
		rows, err := NewReviewRows(7, "hiring_manager_review", &props, testPageURL)
		if err != nil || len(rows) != 0 {
			t.Fatalf("%s: want zero rows, got %v, %v", in, rows, err)
		}
	}
}

func TestNewReviewRowsErrors(t *testing.T) {
	var pe *ParseError
	for _, in := range []string{
		`{}`,
		`{"totalApplicationsWithFilter":"1"}`,
		`{"applications":null}`,
		`{"applications":[{"url":"/applications/review/app_review/2001","person_id":1}]}`,
		`{"applications":[{"id":2001,"url":"/applications/review/app_review/2001"}]}`,
		`{"applications":[{"id":2001,"person_id":1001},{"id":2002}]}`,
	} {
		var p ReviewWrapperProps
		if err := json.Unmarshal([]byte(in), &p); err != nil {
			t.Fatal(err)
		}
		if _, err := NewReviewRows(7, "application_review", &p, testPageURL); !errors.As(err, &pe) {
			t.Errorf("%s: want ParseError, got %v", in, err)
		}
	}
}

// An entry without person_id is a ParseError for the whole queue, so no
// row, and no url built from a zero id, is ever produced for it.
func TestNewReviewRowsMissingPersonIDBuildsNoURL(t *testing.T) {
	var p ReviewWrapperProps
	if err := json.Unmarshal([]byte(`{"applications":[{"id":2001,"person_id":1001},{"id":2002,"url":"/applications/review/app_review/2002"}]}`), &p); err != nil {
		t.Fatal(err)
	}
	rows, err := NewReviewRows(7, "application_review", &p, testPageURL)
	var pe *ParseError
	if !errors.As(err, &pe) || rows != nil {
		t.Fatalf("want ParseError and no rows, got %v, %v", rows, err)
	}
}

func ptr(v int64) *int64 { return &v }

func ptrInt(v int) *int { return &v }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
