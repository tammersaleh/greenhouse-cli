package greenhouse

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestParseApplicationRedirect(t *testing.T) {
	tests := []struct {
		name     string
		location string
		want     int64
		wantErr  bool
	}{
		{"absolute", "https://app6.greenhouse.io/people/1001?application_id=2001", 1001, false},
		{"relative", "/people/1001?application_id=2001", 1001, false},
		{"no query", "/people/1001", 1001, false},
		{"trailing slash", "/people/1001/", 1001, false},
		{"other application in query", "/people/1001?application_id=9", 0, true},
		{"empty", "", 0, true},
		{"sign in", "/users/sign_in", 0, true},
		{"not a person", "/people/abc?application_id=2001", 0, true},
		{"different path", "/dashboard", 0, true},
		{"deeper path", "/people/1001/applications/2001", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseApplicationRedirect(tt.location, 2001)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err %v wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("got %d want %d", got, tt.want)
			}
		})
	}
}

func TestApplicationPaths(t *testing.T) {
	if got := ApplicationResolvePath(2001); got != "/applications/2001" {
		t.Fatal(got)
	}
	if got := RedesignPath(1001, 2001, "stages"); got != "/people/1001/applications/2001/redesign/stages" {
		t.Fatal(got)
	}
	if got := CandidateHeaderPath(1001, 2001); got != "/candidate_profiles/1001/header?application_id=2001" {
		t.Fatal(got)
	}
	if got, err := ServerPath("/application_stages/3001/interviews/redesign"); err != nil || got != "/application_stages/3001/interviews/redesign" {
		t.Fatal(got, err)
	}
	if got, err := ServerPath("https://app6.greenhouse.io/application_stages/3001/interviews/redesign?x=1"); err != nil || got != "/application_stages/3001/interviews/redesign?x=1" {
		t.Fatal(got, err)
	}
	if got, err := ServerPath("/plans/1/candidates?in_stages=Phone+Screen&sort=last_activity+desc"); err != nil || got != "/plans/1/candidates?in_stages=Phone+Screen&sort=last_activity+desc" {
		t.Fatal(got, err)
	}
	if got, err := ServerPath("/a%2Fb/c%20d"); err != nil || got != "/a%2Fb/c%20d" {
		t.Fatal(got, err)
	}
	if _, err := ServerPath(""); err == nil {
		t.Fatal("empty path must fail")
	}
}

const testCandidateDetails = `{
  "candidateName":{"first_name":"Alice","legal_name":"Alice","preferred_name":null,"last_name":"Adams","full_name":"Alice Adams","full_legal_name":"Alice Adams"},
  "educationOptions":{"schoolPath":"/s","degreePath":"/d","disciplinePath":"/x"},
  "details":{
    "currentJob":{"title":"Staff Engineer","company":"Example Corp"},
    "educations":[{"school_name":"Example University","degree":"BS","edit_path":"/e"}],
    "employments":[{"company_name":"Example Corp","title":"Staff Engineer","start_date":"2020-01-01","end_date":null,"edit_path":"/e"}],
    "addresses":[{"id":5,"value":"1 Example St","address_type_id":{"value":1,"label":"Home"}}],
    "tags":[{"label":"tag-from-details","value":1}],
    "customFields":[
      {"id":1,"name":"LinkedIn","value":"https://www.linkedin.com/in/example","value_type":"short_text","field_type":"candidate","options_url":null},
      {"id":2,"name":"Empty","value":null,"value_type":"short_text","field_type":"candidate"},
      {"id":3,"name":"Salary","value":{"amount":1,"unit":"USD"},"value_type":"currency","field_type":"candidate"}
    ],
    "websites":[{"url":"https://example.com","website_type":"Personal","edit_path":"/w"}]
  },
  "permissions":{"canViewPronouns":true},
  "pronouns":"she/her",
  "location":"Example City, EX",
  "referralFields":[]
}`

const testApplicationDetails = `{"details":{"applicationDate":"September 14, 2026","jobName":"Example Engineer","jobLocation":"Remote"},"formsPath":"/f","customFieldsPath":"/c",
  "jobPostQuestions":{"status":"submitted","submitted_through":"Example Engineer","paths":{"sendJobPostQuestionsPath":"/s"},"questions":[
    {"id":1,"label":"Willing to relocate?","value":"<p>Yes</p>","description":"","private":false},
    {"id":2,"label":"Portfolio","value":"<p><a href=\"https://example.com\">https://example.com</a> &amp; more</p>","description":"Share a link","private":false},
    {"id":3,"label":"Desired salary","value":"120000","description":"","private":true},
    {"id":4,"label":"Start date","value":null,"description":"","private":false},
    {"id":5,"label":"Office","value":{"label":"Remote","icon_path":"/i"},"description":"","private":false}
  ]}}`

const testHeader = `{
  "statusLabels":{"isPrivate":false,"source":{"referral":true,"internal":false,"agency":false,"display":"Referral","display_url":null}},
  "tags":[{"label":"tag-a","value":1},{"label":"tag-b","value":2}],
  "isFollowed":true,
  "allJobsPath":"/people/1001","currentJobPath":"/sdash/4563558006",
  "jobId":4563558006,
  "emails":[{"id":1,"email_address":"alice@example.com","email_type":{"value":1,"label":"Personal"}}],
  "phoneNumbers":[{"id":1,"phone_number":"+1 555 0100","phone_type":{"value":1,"label":"Mobile"}}],
  "resume":{"id":7,"downloadUrl":"/person_attachments/7/download","previewUrl":"/person_attachments/7/preview","extension":"pdf"},
  "toggleFollowingPath":"/t"
}`

const testStages = `{"applicationStages":[
  {"id":3001,"hpis_id":7423550006,"name":"Application Review","is_current_stage":false,"app_reviewable":true,"order":1,
   "tasks":[{"type":"application_review","status":"completed","action_time":"2026-09-15T10:00:00.000-07:00","payload":{"name":"Review application"},"stage_name":"Application Review","is_dismissable":false,"dismiss_hash":"x"}],
   "entered_date":"2026-09-14T09:00:00.000-07:00","exit_date":"2026-09-15T10:00:00.000-07:00","days_in_stage":1,"interview_kit_id":11,"offer":false,"is_take_home_test":false,"is_background_check":false,
   "stage_interviews_path":"/application_stages/3001/interviews/redesign","edit_availability_path":"/a"},
  {"id":3002,"hpis_id":7423552006,"name":"Phone Screen","is_current_stage":true,"app_reviewable":false,"order":2,
   "tasks":[{"type":"interview","status":"to_do","action_time":"2026-09-16T10:00:00.000-07:00","payload":{"name":"Phone Screen"}}],
   "entered_date":"2026-09-15T10:00:00.000-07:00","exit_date":null,"days_in_stage":3,"interview_kit_id":12,"offer":false,"is_take_home_test":false,"is_background_check":false,
   "stage_interviews_path":"/application_stages/3002/interviews/redesign"},
  {"id":3003,"hpis_id":7423553006,"name":"Offer","is_current_stage":false,"app_reviewable":false,"order":3,
   "tasks":[],"entered_date":null,"exit_date":null,"days_in_stage":null,"interview_kit_id":null,"offer":true,"is_take_home_test":false,"is_background_check":false,
   "stage_interviews_path":"/application_stages/3003/interviews/redesign"}
]}`

func decode[T any](t *testing.T, s string) *T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return &v
}

// jsonOf encodes v without HTML escaping so expectations read as served.
func jsonOf(t *testing.T, v any) string {
	t.Helper()
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func TestNewApplicationRow(t *testing.T) {
	row, err := NewApplicationRow("2001", 2001, 1001,
		decode[CandidateDetails](t, testCandidateDetails),
		decode[ApplicationDetails](t, testApplicationDetails),
		decode[CandidateHeader](t, testHeader),
		decode[ApplicationStagesResponse](t, testStages), testPageURL)
	if err != nil {
		t.Fatal(err)
	}
	got := jsonOf(t, row)
	want := `{"input":"2001","application_id":2001,"person_id":1001,"job_id":4563558006,"job_name":"Example Engineer","job_location":"Remote",` +
		`"applied_at":"September 14, 2026","applied_at_iso":"2026-09-14",` +
		`"name":"Alice Adams","first_name":"Alice","last_name":"Adams","preferred_name":null,"pronouns":"she/her",` +
		`"emails":[{"type":"Personal","value":"alice@example.com"}],"phones":[{"type":"Mobile","value":"+1 555 0100"}],"addresses":[{"type":"Home","value":"1 Example St"}],` +
		`"location":"Example City, EX","company":"Example Corp","title":"Staff Engineer",` +
		`"employment":[{"company_name":"Example Corp","end_date":null,"start_date":"2020-01-01","title":"Staff Engineer"}],` +
		`"education":[{"degree":"BS","school_name":"Example University"}],` +
		`"websites":[{"url":"https://example.com","website_type":"Personal"}],` +
		`"source":"Referral","is_referral":true,"is_internal":false,"is_agency":false,"is_private":false,"tags":["tag-a","tag-b"],"followed":true,` +
		`"current_stage":"Phone Screen","current_stage_id":3002,"has_resume":true,` +
		`"custom_fields":{"LinkedIn":"https://www.linkedin.com/in/example","Salary":{"amount":1,"unit":"USD"}},` +
		`"questions":[{"question":"Willing to relocate?","answer":"<p>Yes</p>","answer_text":"Yes","private":false},` +
		`{"question":"Portfolio","answer":"<p><a href=\"https://example.com\">https://example.com</a> &amp; more</p>","answer_text":"https://example.com & more","private":false},` +
		`{"question":"Desired salary","answer":"120000","answer_text":"120000","private":true},` +
		`{"question":"Start date","answer":null,"answer_text":null,"private":false},` +
		`{"question":"Office","answer":{"label":"Remote"},"answer_text":null,"private":false}],` +
		`"url":"https://gh.example/people/1001?application_id=2001"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, leak := range []string{"downloadUrl", "previewUrl", "_path", "person_attachments"} {
		if contains(got, leak) {
			t.Fatalf("row leaks %q", leak)
		}
	}
}

func TestNewApplicationRowNullsAndEmpties(t *testing.T) {
	cd := decode[CandidateDetails](t, `{"candidateName":{"first_name":"Bob","last_name":"Brown","full_name":"Bob Brown","preferred_name":"Bobby"},"details":{"currentJob":{"title":null,"company":null},"customFields":[]},"pronouns":null,"location":null}`)
	ad := decode[ApplicationDetails](t, `{"details":{"applicationDate":"not a date","jobName":"J","jobLocation":"L"}}`)
	hd := decode[CandidateHeader](t, `{"statusLabels":{"isPrivate":true,"source":{"referral":false,"internal":false,"agency":false,"display":"Jobs page"}},"tags":[],"isFollowed":false,"jobId":1,"emails":[],"phoneNumbers":[],"resume":null}`)
	st := decode[ApplicationStagesResponse](t, `{"applicationStages":[{"id":1,"hpis_id":2,"name":"S","is_current_stage":false,"order":1,"tasks":[]}]}`)
	row, err := NewApplicationRow("2002", 2002, 1002, cd, ad, hd, st, testPageURL)
	if err != nil {
		t.Fatal(err)
	}
	got := jsonOf(t, row)
	for _, want := range []string{
		`"applied_at":"not a date"`, `"preferred_name":"Bobby"`, `"pronouns":null`, `"location":null`,
		`"company":null`, `"title":null`, `"emails":[]`, `"phones":[]`, `"addresses":[]`,
		`"employment":[]`, `"education":[]`, `"websites":[]`, `"tags":[]`, `"has_resume":false`,
		`"current_stage":null`, `"current_stage_id":null`, `"custom_fields":{}`, `"is_private":true`, `"questions":[]`,
	} {
		if !contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if contains(got, "applied_at_iso") {
		t.Fatalf("unparsed date must not carry applied_at_iso: %s", got)
	}
}

const testScorecards = `{"scorecards":[
  {"id":5001,"notes":"<p>Strong &amp; clear</p><p>Hire</p>","private_notes":null,"interview_name":"Phone Screen","interviewer_name":"Carol Chen",
   "view_path":"/scorecards/5001","edit_path":"/scorecards/5001/edit","destroy_path":"/scorecards/5001",
   "scorecard_questions":[{"question":"Why?","answer":"Because","edit_path":"/q"}],"candidate_rating_id":3,"overall_recommendation":"yes",
   "candidate_attributes":[{"name":"Communication","rating":"yes","icon_path":"/i"}],"updated_at":"2026-09-16T12:00:00.000-07:00","can_edit":false,"edited":true,"transferred":false}
 ],"awaiting_feedback":[],"candidate_attributes":{"all":[],"by_interviewer":[],"by_stage":[]}}`

func TestNewScorecardRows(t *testing.T) {
	rows, err := NewScorecardRows("2001", 2001, decode[ScorecardsResponse](t, testScorecards), map[int64]int64{5001: 9001}, 9001)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows: %d", len(rows))
	}
	got := jsonOf(t, rows[0])
	want := `{"input":"2001","application_id":2001,"scorecard_id":5001,"interview":"Phone Screen","interviewer":"Carol Chen","interviewer_id":9001,"is_mine":true,"submitted_at":"2026-09-16T12:00:00.000-07:00","overall_recommendation":"yes","edited":true,` +
		`"body":"<p>Strong &amp; clear</p><p>Hire</p>","body_text":"Strong & clear\nHire",` +
		`"attributes":[{"name":"Communication","rating":"yes"}],"questions":[{"answer":"Because","question":"Why?"}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	empty, err := NewScorecardRows("2001", 2001, decode[ScorecardsResponse](t, `{"scorecards":[],"awaiting_feedback":[]}`), nil, 9001)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty: %v %v", empty, err)
	}
	nullLists, err := NewScorecardRows("2001", 2001, decode[ScorecardsResponse](t, `{"scorecards":[{"id":1,"notes":"","candidate_attributes":null,"scorecard_questions":null}]}`), nil, 9001)
	if err != nil {
		t.Fatal(err)
	}
	if s := jsonOf(t, nullLists[0]); !contains(s, `"attributes":[]`) || !contains(s, `"questions":[]`) || !contains(s, `"body_text":""`) {
		t.Fatalf("null lists must be arrays: %s", s)
	}
}

// TestScorecardOwnership covers the interviewer_id / is_mine tri-state:
// known interviewer and known session user decide it, anything unknown is
// null.
func TestScorecardOwnership(t *testing.T) {
	resp := decode[ScorecardsResponse](t, `{"scorecards":[{"id":5001},{"id":5002},{"id":5003}]}`)
	owners := map[int64]int64{5001: 9001, 5002: 9002}
	cases := []struct {
		name        string
		sessionUser int64
		want        []string
	}{
		{"session user known", 9001, []string{`"interviewer_id":9001,"is_mine":true`, `"interviewer_id":9002,"is_mine":false`, `"interviewer_id":null,"is_mine":null`}},
		{"session user unknown", 0, []string{`"interviewer_id":9001,"is_mine":null`, `"interviewer_id":9002,"is_mine":null`, `"interviewer_id":null,"is_mine":null`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := NewScorecardRows("2001", 2001, resp, owners, tc.sessionUser)
			if err != nil || len(rows) != 3 {
				t.Fatalf("rows: %v %v", rows, err)
			}
			for i, want := range tc.want {
				if got := jsonOf(t, rows[i]); !contains(got, want) {
					t.Errorf("row %d: want %s in %s", i, want, got)
				}
			}
		})
	}
	// No owners at all (the join was skipped or failed) is null everywhere.
	rows, err := NewScorecardRows("2001", 2001, resp, nil, 9001)
	if err != nil || !contains(jsonOf(t, rows[0]), `"interviewer_id":null,"is_mine":null`) {
		t.Fatalf("nil owners: %v %v", rows, err)
	}
}

func TestScorecardOwners(t *testing.T) {
	stages := decode[ApplicationStagesResponse](t, testStages).ApplicationStages
	var ivs []StageInterview
	if err := json.Unmarshal([]byte(testPhoneScreenInterviews), &ivs); err != nil {
		t.Fatal(err)
	}
	owners := ScorecardOwners([]StageInterviews{{Stage: (*stages)[0]}, {Stage: (*stages)[1], Interviews: ivs}})
	// Carol Chen (9001) submitted 5001; Bob Brown has no scorecard yet.
	if len(owners) != 1 || owners[5001] != 9001 {
		t.Fatalf("owners: %v", owners)
	}
	if ScorecardOwners(nil) != nil {
		t.Fatal("no stages is a nil map")
	}
	// An interviewer without a user_id never owns a scorecard.
	var noUser []StageInterview
	if err := json.Unmarshal([]byte(`[{"name":"X","interviewers":[{"display_name":"Alice Adams","user_id":null,"scorecard":{"id":5009}}]}]`), &noUser); err != nil {
		t.Fatal(err)
	}
	if owners := ScorecardOwners([]StageInterviews{{Interviews: noUser}}); len(owners) != 0 {
		t.Fatalf("zero user_id must not own: %v", owners)
	}
}

func TestNewApplicationStageRows(t *testing.T) {
	rows, err := NewApplicationStageRows("2001", 2001, decode[ApplicationStagesResponse](t, testStages))
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows: %d", len(rows))
	}
	got := jsonOf(t, rows[0])
	want := `{"input":"2001","application_id":2001,"stage_id":3001,"interview_stage_id":7423550006,"stage":"Application Review","order":1,"is_current":false,"app_reviewable":true,` +
		`"entered_at":"2026-09-14T09:00:00.000-07:00","exited_at":"2026-09-15T10:00:00.000-07:00","days_in_stage":1,"task_count":1,` +
		`"tasks":[{"type":"application_review","status":"completed","name":"Review application","action_time":"2026-09-15T10:00:00.000-07:00"}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	offer := jsonOf(t, rows[2])
	for _, want := range []string{`"entered_at":null`, `"exited_at":null`, `"days_in_stage":null`, `"task_count":0`, `"tasks":[]`, `"is_current":false`} {
		if !contains(offer, want) {
			t.Errorf("offer row missing %s: %s", want, offer)
		}
	}
	if contains(got, "_path") || contains(offer, "_path") {
		t.Fatal("stage rows must not carry paths")
	}
}

const testPhoneScreenInterviews = `[
  {"id":6001,"starts_at":"2026-09-18T10:00:00.000-07:00","ends_at":"2026-09-18T10:30:00.000-07:00","hiring_plan_id":4563558006,"hiring_plan_interview_step_id":8001,
   "location":"Zoom","video_conferencing_provider":{"key":"zoom"},"video_conferencing_join_url":"https://zoom.example.com/j/1","name":"Phone Screen","priority":1,
   "schedule_path":"/s","interview_kit_id":7001,"view_interview_kit_path":"/guides/7001/people/1001?application_id=2001","new_scorecard_path":"/guides/7001/people/1001?application_id=2001#scorecard",
   "take_home_test":false,"status":"COMPLETE","scorecard_only":false,
   "interviewers":[
     {"id":1,"display_name":"Carol Chen","user_id":9001,"interview_id":6001,"needs_scorecard":false,"scorecard_view_path":"/v",
      "scorecard":{"id":5001,"notes":"<p>x</p>","overall_recommendation":"yes","view_path":"/scorecards/5001"}},
     {"id":2,"display_name":"Bob Brown","user_id":9002,"interview_id":6001,"needs_scorecard":true,"scorecard":null}
   ]},
  {"id":null,"starts_at":null,"ends_at":null,"hiring_plan_id":null,"hiring_plan_interview_step_id":8002,"location":null,"video_conferencing_provider":null,"video_conferencing_join_url":null,
   "name":"Hiring Manager Screen","priority":2,"interview_kit_id":null,"take_home_test":false,"status":"TO_BE_SCHEDULED","scorecard_only":false,"interviewers":[]},
  {"id":6003,"starts_at":null,"ends_at":null,"hiring_plan_interview_step_id":8003,"location":null,"video_conferencing_provider":null,
   "name":"Onsite","priority":3,"interview_kit_id":7003,"view_interview_kit_path":"/guides/7003/people/1001?application_id=2001","take_home_test":false,"status":"SKIPPED","scorecard_only":false,"interviewers":[]}
]`

func TestNewInterviewRows(t *testing.T) {
	stage := (*decode[ApplicationStagesResponse](t, testStages).ApplicationStages)[1]
	var ivs []StageInterview
	if err := json.Unmarshal([]byte(testPhoneScreenInterviews), &ivs); err != nil {
		t.Fatal(err)
	}
	rows := NewInterviewRows("2001", 2001, 1001, stage, ivs, testPageURL)
	if len(rows) != 3 {
		t.Fatalf("rows: %d", len(rows))
	}
	got := jsonOf(t, rows[0])
	want := `{"input":"2001","application_id":2001,"stage":"Phone Screen","stage_id":3002,"interview_stage_id":7423552006,"interview":"Phone Screen","interview_id":6001,"interview_step_id":8001,"status":"COMPLETE",` +
		`"scheduled_at":"2026-09-18T10:00:00.000-07:00","ends_at":"2026-09-18T10:30:00.000-07:00","location":"Zoom","video_provider":"zoom",` +
		`"interviewers":[{"name":"Carol Chen","user_id":9001,"needs_scorecard":false,"scorecard_id":5001,"scorecard_submitted":true},{"name":"Bob Brown","user_id":9002,"needs_scorecard":true,"scorecard_id":null,"scorecard_submitted":false}],` +
		`"scorecard_submitted":true,"take_home_test":false,"scorecard_only":false,"priority":1,` +
		`"interview_kit_id":7001,"scorecard_url":"https://gh.example/guides/7001/people/1001?application_id=2001#scorecard"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// A provider object without a key is a null video_provider.
	var keyless []StageInterview
	if err := json.Unmarshal([]byte(`[{"name":"X","video_conferencing_provider":{"key":null},"interviewers":[]}]`), &keyless); err != nil {
		t.Fatal(err)
	}
	if got := jsonOf(t, NewInterviewRows("2001", 2001, 1001, stage, keyless, testPageURL)[0]); !contains(got, `"video_provider":null`) {
		t.Fatalf("keyless provider: %s", got)
	}
	unscheduled := jsonOf(t, rows[1])
	for _, want := range []string{`"interview_id":null`, `"scheduled_at":null`, `"ends_at":null`, `"location":null`, `"video_provider":null`, `"interviewers":[]`, `"scorecard_submitted":false`, `"status":"TO_BE_SCHEDULED"`,
		`"interview_kit_id":null`, `"scorecard_url":null`} {
		if !contains(unscheduled, want) {
			t.Errorf("unscheduled row missing %s: %s", want, unscheduled)
		}
	}
	// The link is emitted whatever the status says.
	skipped := jsonOf(t, rows[2])
	for _, want := range []string{`"status":"SKIPPED"`, `"interview_kit_id":7003`, `"scorecard_url":"https://gh.example/guides/7003/people/1001?application_id=2001#scorecard"`} {
		if !contains(skipped, want) {
			t.Errorf("skipped row missing %s: %s", want, skipped)
		}
	}
	for _, leak := range []string{"join_url", "zoom.example.com", "_path", "notes"} {
		if contains(got, leak) || contains(unscheduled, leak) {
			t.Fatalf("interview rows leak %q", leak)
		}
	}
}

const testActivityFeed = `{"activity_feed":[
  {"id":7001,"type":"email","activity_path":"/notes/7001","author":"Carol Chen","subject":"Interview confirmation","body":"<p>See you &amp; team</p><p>Thanks</p>","raw_body":"...",
   "created_at":"2026-09-17T08:00:00.000-07:00","visibility":"publicly_visible","email_from":"carol@example.com","email_to":"alice@example.com","email_cc":"","interview":null,"can_edit":false},
  {"id":7002,"type":"interview","activity_path":"/scorecards/5001","author":"Carol Chen","subject":null,"body":"<div>Scorecard submitted</div>","raw_body":null,
   "created_at":"2026-09-18T11:00:00.000-07:00","visibility":"admin_only_visible","email_from":null,"email_to":null,"email_cc":"","interview":{"scorecard_path":"/scorecards/5001","step_name":"Phone Screen"}},
  {"id":7003,"type":"activity","activity_path":"/notes/7003","author":"Bob Brown","subject":null,"body":"moved to Phone Screen","raw_body":"moved to Phone Screen",
   "created_at":"2026-09-15T10:00:00.000-07:00","visibility":"admin_only_visible","email_from":null,"email_to":null,"email_cc":"bob@example.com"}
 ],"has_more":true}`

func TestNewActivityRows(t *testing.T) {
	feed := decode[ActivityFeedResponse](t, testActivityFeed)
	rows, err := NewActivityRows("2001", 2001, feed)
	if err != nil || len(rows) != 3 || !feed.HasMore {
		t.Fatalf("rows %d has_more %v", len(rows), feed.HasMore)
	}
	got := jsonOf(t, rows[0])
	want := `{"input":"2001","application_id":2001,"activity_id":7001,"kind":"email","author":"Carol Chen","created_at":"2026-09-17T08:00:00.000-07:00","subject":"Interview confirmation","visibility":"publicly_visible",` +
		`"email_from":"carol@example.com","email_to":"alice@example.com",` +
		`"body":"<p>See you &amp; team</p><p>Thanks</p>","body_text":"See you & team\nThanks"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	second := jsonOf(t, rows[1])
	for _, bad := range []string{"email_from", "email_to", "email_cc", "scorecard_path", "raw_body", "activity_path", "interview"} {
		if contains(second, `"`+bad+`":`) {
			t.Errorf("row 2 must not carry %s: %s", bad, second)
		}
	}
	if !contains(second, `"subject":null`) || !contains(second, `"kind":"interview"`) || !contains(second, `"activity_id":7002`) {
		t.Errorf("row 2: %s", second)
	}
	if third := jsonOf(t, rows[2]); !contains(third, `"email_cc":"bob@example.com"`) || contains(third, "email_from") {
		t.Errorf("row 3: %s", third)
	}
}

func TestNewApplicationRowQuestionsAbsentOrEmpty(t *testing.T) {
	// jobPostQuestions null or absent, or questions null or empty (the
	// to_be_sent state), is questions: [], never a ParseError.
	cd := decode[CandidateDetails](t, `{"candidateName":{"full_name":"Bob Brown"},"details":{}}`)
	hd := decode[CandidateHeader](t, `{"statusLabels":{"source":{}}}`)
	st := decode[ApplicationStagesResponse](t, `{"applicationStages":[]}`)
	for name, ad := range map[string]string{
		"absent":          `{"details":{}}`,
		"null":            `{"details":{},"jobPostQuestions":null}`,
		"questions null":  `{"details":{},"jobPostQuestions":{"status":"to_be_sent","questions":null}}`,
		"questions empty": `{"details":{},"jobPostQuestions":{"status":"to_be_sent","submitted_through":null,"questions":[]}}`,
	} {
		row, err := NewApplicationRow("2002", 2002, 1002, cd, decode[ApplicationDetails](t, ad), hd, st, testPageURL)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := jsonOf(t, row); !contains(got, `"questions":[]`) {
			t.Errorf("%s: missing questions: [] in %s", name, got)
		}
	}
}

func TestNewApplicationRowQuestionBadValue(t *testing.T) {
	cd := decode[CandidateDetails](t, `{"candidateName":{"full_name":"Bob Brown"},"details":{}}`)
	hd := decode[CandidateHeader](t, `{"statusLabels":{"source":{}}}`)
	st := decode[ApplicationStagesResponse](t, `{"applicationStages":[]}`)
	ad := &ApplicationDetails{}
	ad.JobPostQuestions = &jobPostQuestions{Questions: []jobPostQuestion{{Label: "Q", Value: json.RawMessage(`{bad`)}}}
	var pe *ParseError
	if _, err := NewApplicationRow("2002", 2002, 1002, cd, ad, hd, st, testPageURL); !errors.As(err, &pe) {
		t.Fatalf("undecodable question value: %v", err)
	}
}

func TestRowBuildersRequireListKeys(t *testing.T) {
	// A payload lacking its list key is a ParseError, never an empty result.
	var pe *ParseError
	if _, err := NewApplicationStageRows("2001", 2001, decode[ApplicationStagesResponse](t, `{}`)); !errors.As(err, &pe) {
		t.Fatalf("stages without the key: %v", err)
	}
	if _, err := NewApplicationStageRows("2001", 2001, decode[ApplicationStagesResponse](t, `{"applicationStages":[]}`)); err != nil {
		t.Fatalf("empty stages is not an error: %v", err)
	}
	if _, err := NewScorecardRows("2001", 2001, decode[ScorecardsResponse](t, `{"awaiting_feedback":[]}`), nil, 0); !errors.As(err, &pe) {
		t.Fatalf("scorecards without the key: %v", err)
	}
	if _, err := NewActivityRows("2001", 2001, decode[ActivityFeedResponse](t, `{"has_more":false}`)); !errors.As(err, &pe) {
		t.Fatalf("feed without the key: %v", err)
	}
	cd := decode[CandidateDetails](t, `{"candidateName":{"full_name":"Bob Brown"},"details":{}}`)
	ad := decode[ApplicationDetails](t, `{"details":{}}`)
	hd := decode[CandidateHeader](t, `{"statusLabels":{"source":{}}}`)
	if _, err := NewApplicationRow("2002", 2002, 1002, cd, ad, hd, decode[ApplicationStagesResponse](t, `{}`), testPageURL); !errors.As(err, &pe) {
		t.Fatalf("get with stages lacking the key: %v", err)
	}
	if _, err := NewApplicationRow("2002", 2002, 1002, decode[CandidateDetails](t, `{}`), ad, hd, decode[ApplicationStagesResponse](t, `{"applicationStages":[]}`), testPageURL); !errors.As(err, &pe) {
		t.Fatalf("get with candidate_details lacking candidateName: %v", err)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
