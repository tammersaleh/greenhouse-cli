package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/auth"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// Synthetic payloads for application 2001 of person 1001. Shapes follow the
// live captures of 2026-10-09; every value is invented.

const appCandidateDetailsJSON = `{
  "candidateName":{"first_name":"Alice","legal_name":"Alice","preferred_name":null,"last_name":"Adams","full_name":"Alice Adams","full_legal_name":"Alice Adams"},
  "educationOptions":{"schoolPath":"/s"},
  "details":{"currentJob":{"title":"Staff Engineer","company":"Example Corp"},"educations":[],"employments":[],
    "addresses":[{"id":5,"value":"1 Example St","address_type_id":{"value":1,"label":"Home"}}],
    "tags":[{"label":"tag-a","value":1}],
    "customFields":[{"id":1,"name":"LinkedIn","value":"https://www.linkedin.com/in/example","options_url":null},{"id":2,"name":"Empty","value":null},
      {"id":3,"name":"Portfolio","value":{"label":"deck.pdf","download_url":"/person_attachments/9/download"}}],
    "websites":[{"url":"https://example.com","website_type":"Personal","edit_path":"/w"}]},
  "pronouns":null,"location":null}`

const appApplicationDetailsJSON = `{"details":{"applicationDate":"September 14, 2026","jobName":"Example Engineer","jobLocation":"Remote"},"formsPath":"/f",
  "jobPostQuestions":{"status":"submitted","paths":{"sendJobPostQuestionsPath":"/s"},"questions":[
    {"id":1,"label":"Willing to relocate?","value":"<p>Yes</p>","description":"","private":false},
    {"id":2,"label":"Desired salary","value":null,"description":"","private":true}]}}`

func appHeaderJSON(resume bool) string {
	r := "null"
	if resume {
		r = `{"id":7,"downloadUrl":"/person_attachments/7/download","previewUrl":"/person_attachments/7/preview","extension":"pdf"}`
	}
	return `{"statusLabels":{"isPrivate":false,"source":{"referral":true,"internal":false,"agency":false,"display":"Referral","display_url":null}},
  "tags":[{"label":"tag-a","value":1}],"isFollowed":true,"allJobsPath":"/people/1001","currentJobPath":"/sdash/4563558006","jobId":4563558006,
  "emails":[{"id":1,"email_address":"alice@example.com","email_type":{"value":1,"label":"Personal"}}],
  "phoneNumbers":[{"id":1,"phone_number":"+1 555 0100","phone_type":{"value":1,"label":"Mobile"}}],
  "resume":` + r + `,"toggleFollowingPath":"/t"}`
}

const appStagesJSON = `{"applicationStages":[
  {"id":3001,"hpis_id":7423550006,"name":"Application Review","is_current_stage":false,"app_reviewable":true,"order":1,
   "tasks":[{"type":"application_review","status":"completed","action_time":"2026-09-15T10:00:00.000-07:00","payload":{"name":"Review application"}}],
   "entered_date":"2026-09-14T09:00:00.000-07:00","exit_date":"2026-09-15T10:00:00.000-07:00","days_in_stage":1,"stage_interviews_path":"/application_stages/3001/interviews/redesign"},
  {"id":3003,"hpis_id":7423553006,"name":"Offer","is_current_stage":false,"app_reviewable":false,"order":3,"tasks":[],
   "entered_date":null,"exit_date":null,"days_in_stage":null,"stage_interviews_path":"/application_stages/3003/interviews/redesign"},
  {"id":3002,"hpis_id":7423552006,"name":"Phone Screen","is_current_stage":true,"app_reviewable":false,"order":2,
   "tasks":[{"type":"interview","status":"to_do","action_time":"2026-09-16T10:00:00.000-07:00","payload":{"name":"Phone Screen"}}],
   "entered_date":"2026-09-15T10:00:00.000-07:00","exit_date":null,"days_in_stage":3,"stage_interviews_path":"/application_stages/3002/interviews/redesign"}
]}`

const appScorecardsJSON = `{"scorecards":[
  {"id":5001,"notes":"<p>Strong &amp; clear</p><p>Hire</p>","interview_name":"Phone Screen","interviewer_name":"Carol Chen","view_path":"/scorecards/5001",
   "scorecard_questions":[],"overall_recommendation":"yes","candidate_attributes":[],"updated_at":"2026-09-16T12:00:00.000-07:00","edited":false}
 ],"awaiting_feedback":[],"candidate_attributes":{"all":[],"by_interviewer":[],"by_stage":[]}}`

const appActivityJSON = `{"activity_feed":[
  {"id":7001,"type":"email","activity_path":"/notes/7001","author":"Carol Chen","subject":"Interview confirmation","body":"<p>See you &amp; team</p><p>Thanks</p>",
   "created_at":"2026-09-17T08:00:00.000-07:00","visibility":"publicly_visible","email_from":"carol@example.com","email_to":"alice@example.com","email_cc":""},
  {"id":7003,"type":"activity","activity_path":"/notes/7003","author":"Bob Brown","subject":null,"body":"moved to Phone Screen",
   "created_at":"2026-09-15T10:00:00.000-07:00","visibility":"admin_only_visible","email_from":null,"email_to":null,"email_cc":""}
 ],"has_more":false}`

const appPhoneScreenInterviewsJSON = `[
  {"id":6001,"starts_at":"2026-09-18T10:00:00.000-07:00","ends_at":"2026-09-18T10:30:00.000-07:00","hiring_plan_interview_step_id":8001,"location":"Zoom",
   "video_conferencing_provider":{"key":"zoom"},"video_conferencing_join_url":"https://zoom.example.com/j/1","name":"Phone Screen","priority":1,"schedule_path":"/s",
   "interview_kit_id":7001,"view_interview_kit_path":"/guides/7001/people/1001?application_id=2001","new_scorecard_path":"/guides/7001/people/1001?application_id=2001#scorecard",
   "take_home_test":false,"status":"COMPLETE","scorecard_only":false,
   "interviewers":[{"id":1,"display_name":"Carol Chen","user_id":9001,"needs_scorecard":false,"scorecard_view_path":"/scorecards/5001","scorecard_edit_path":"/scorecards/5001/edit","scorecard":{"id":5001,"notes":"<p>x</p>","view_path":"/v"}}]},
  {"id":null,"starts_at":null,"ends_at":null,"hiring_plan_interview_step_id":8002,"location":null,"video_conferencing_provider":null,"video_conferencing_join_url":null,
   "name":"Hiring Manager Screen","priority":2,"interview_kit_id":null,"take_home_test":false,"status":"TO_BE_SCHEDULED","scorecard_only":false,"interviewers":[]}
]`

const appReviewInterviewsJSON = `[{"id":null,"starts_at":null,"ends_at":null,"hiring_plan_interview_step_id":8000,"name":"Application Review","priority":1,"take_home_test":false,"status":"COLLECT_FEEDBACK","scorecard_only":false,"interviewers":[]}]`

// assertNoLeak fails when any serialized row carries an attachment link,
// a join URL, or a key ending in _path or Url, at any depth.
func assertNoLeak(t *testing.T, rows []map[string]any) {
	t.Helper()
	for _, row := range rows {
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"person_attachments", "join_url", `_path"`, `Url"`, `_url"`} {
			if strings.Contains(string(b), bad) {
				t.Errorf("row leaks %s: %s", bad, b)
			}
		}
	}
}

// appFixtures is what the fake serves for one application.
type appFixtures struct {
	candidateDetails, applicationDetails, header, stages, scorecards, activity string
	interviews                                                                 map[string]string // stage id -> JSON array
}

func defaultAppFixtures() appFixtures {
	return appFixtures{
		candidateDetails: appCandidateDetailsJSON, applicationDetails: appApplicationDetailsJSON, header: appHeaderJSON(true),
		stages: appStagesJSON, scorecards: appScorecardsJSON, activity: appActivityJSON,
		interviews: map[string]string{"3001": appReviewInterviewsJSON, "3002": appPhoneScreenInterviewsJSON, "3003": "[]"},
	}
}

// serveApplication installs the resolver redirect for app -> person and
// every detail endpoint. JSON endpoints demand the live session and the XHR
// header; location is the resolver's Location header.
func serveApplication(f *fakeGreenhouse, app, person int64, location string, fx appFixtures) {
	f.handle(fmt.Sprintf("/applications/%d", app), func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
			return
		}
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusFound)
	})
	jsonHandler := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if sessionOf(r) != "live-session" {
				http.Redirect(w, r, "/users/sign_in.json", http.StatusFound)
				return
			}
			if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, body)
		}
	}
	base := fmt.Sprintf("/people/%d/applications/%d/redesign/", person, app)
	f.handle(base+"candidate_details", jsonHandler(fx.candidateDetails))
	f.handle(base+"application_details", jsonHandler(fx.applicationDetails))
	f.handle(base+"stages", jsonHandler(fx.stages))
	f.handle(base+"scorecards", jsonHandler(fx.scorecards))
	f.handle(base+"activity_feed", jsonHandler(fx.activity))
	f.handle(fmt.Sprintf("/candidate_profiles/%d/header", person), jsonHandler(fx.header))
	for stage, body := range fx.interviews {
		f.handle("/application_stages/"+stage+"/interviews/redesign", jsonHandler(body))
	}
}

func TestApplicationGet(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, f.srv.URL+"/people/1001?application_id=2001", defaultAppFixtures())
	rows, _, err := run(t, f, "", "application", "get", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows: %v", rows)
	}
	row := rows[0]
	want := map[string]any{
		"input": "2001", "application_id": float64(2001), "person_id": float64(1001), "job_id": float64(4563558006),
		"job_name": "Example Engineer", "job_location": "Remote", "applied_at": "September 14, 2026", "applied_at_iso": "2026-09-14",
		"name": "Alice Adams", "first_name": "Alice", "last_name": "Adams", "preferred_name": nil, "pronouns": nil,
		"location": nil, "company": "Example Corp", "title": "Staff Engineer", "source": "Referral",
		"is_referral": true, "is_internal": false, "is_agency": false, "is_private": false, "followed": true,
		"current_stage": "Phone Screen", "current_stage_id": float64(3002), "has_resume": true,
		// url is built from --api-url (the fake's address) and the ids.
		"url": f.srv.URL + "/people/1001?application_id=2001",
	}
	for k, v := range want {
		if got, ok := row[k]; !ok || fmt.Sprint(got) != fmt.Sprint(v) {
			t.Errorf("%s: got %v (present %v) want %v", k, got, ok, v)
		}
	}
	if fmt.Sprint(row["emails"]) != "[map[type:Personal value:alice@example.com]]" || fmt.Sprint(row["phones"]) != "[map[type:Mobile value:+1 555 0100]]" || fmt.Sprint(row["addresses"]) != "[map[type:Home value:1 Example St]]" {
		t.Errorf("contacts: %v %v %v", row["emails"], row["phones"], row["addresses"])
	}
	if fmt.Sprint(row["tags"]) != "[tag-a]" || fmt.Sprint(row["custom_fields"]) != "map[LinkedIn:https://www.linkedin.com/in/example Portfolio:map[label:deck.pdf]]" {
		t.Errorf("tags/custom_fields: %v %v", row["tags"], row["custom_fields"])
	}
	if fmt.Sprint(row["websites"]) != "[map[url:https://example.com website_type:Personal]]" || fmt.Sprint(row["employment"]) != "[]" || fmt.Sprint(row["education"]) != "[]" {
		t.Errorf("passthroughs: %v %v %v", row["websites"], row["employment"], row["education"])
	}
	if fmt.Sprint(row["questions"]) != "[map[answer:<p>Yes</p> answer_text:Yes private:false question:Willing to relocate?] map[answer:<nil> answer_text:<nil> private:true question:Desired salary]]" {
		t.Errorf("questions: %v", row["questions"])
	}
	if _, ok := row["resume"]; ok {
		t.Error("leaked resume")
	}
	assertNoLeak(t, rows)
	if m := meta(t, rows); m["has_more"] != false || m["error_count"] != nil {
		t.Fatalf("meta: %v", m)
	}
	// One resolution, then the four detail requests, all as XHR.
	var paths []string
	for _, r := range f.requests {
		paths = append(paths, r.Path)
		if r.Path != "/applications/2001" && r.XHR != "XMLHttpRequest" {
			t.Errorf("%s fetched without XHR headers", r.Path)
		}
	}
	if fmt.Sprint(paths) != "[/applications/2001 /people/1001/applications/2001/redesign/candidate_details /people/1001/applications/2001/redesign/application_details /candidate_profiles/1001/header /people/1001/applications/2001/redesign/stages]" {
		t.Fatalf("requests: %v", paths)
	}
}

func TestApplicationGetNoResume(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	fx := defaultAppFixtures()
	fx.header = appHeaderJSON(false)
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	rows, _, err := run(t, f, "", "application", "get", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["has_resume"] != false {
		t.Fatalf("row: %v", rows[0])
	}
}

func TestApplicationResolverFailures(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	// 2002 answers 200 with a page instead of the redirect.
	f.handle("/applications/2002", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><body>not here</body></html>")
	})
	// 2003 redirects somewhere that is not a person.
	f.handle("/applications/2003", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dashboard", http.StatusFound)
	})
	// 2004 is not registered: 404.
	// 2005 answers 500, which is what the live tenant does for an unknown id.
	f.handle("/applications/2005", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "<html>We're sorry, but something went wrong.</html>", http.StatusInternalServerError)
	})
	rows, _, err := run(t, f, "", "application", "get", "abc", "2002", "2001", "2003", "2004", "2005")
	wantExit(t, err, output.ExitGeneral, "")
	if len(rows) != 7 {
		t.Fatalf("rows: %v", rows)
	}
	if rows[0]["error"] != "invalid_application_id" || rows[0]["input"] != "abc" {
		t.Errorf("row 0: %v", rows[0])
	}
	for i, in := range map[int]string{1: "2002", 3: "2003", 4: "2004", 5: "2005"} {
		if rows[i]["error"] != "application_not_found" || rows[i]["input"] != in {
			t.Errorf("row %d: %v", i, rows[i])
		}
	}
	if rows[2]["application_id"] != float64(2001) || rows[2]["error"] != nil {
		t.Errorf("row 2: %v", rows[2])
	}
	if m := meta(t, rows); m["error_count"] != float64(5) || m["error"] != nil {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/applications/abc") != 0 {
		t.Fatal("non-numeric input must not reach the network")
	}
	if f.count("/applications/2005") != 1 {
		t.Fatalf("a resolver 500 must not be retried, got %d requests", f.count("/applications/2005"))
	}
}

func TestApplicationResolverGatewayErrorIsHTTPError(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	// A 502 is retried; when the budget runs out it is a transport failure,
	// not evidence that the application is missing.
	f.handle("/applications/2006", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	})
	rows, _, err := run(t, f, "", "application", "get", "2006")
	wantExit(t, err, output.ExitGeneral, "")
	if rows[0]["error"] != "http_error" || rows[0]["input"] != "2006" {
		t.Fatalf("row: %v", rows[0])
	}
	if f.count("/applications/2006") != 3 {
		t.Fatalf("502 must use the retry budget, got %d requests", f.count("/applications/2006"))
	}
}

func TestApplicationResolverRateLimitIsFatal(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/applications/2007", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	})
	rows, _, err := run(t, f, "", "application", "get", "2007")
	wantExit(t, err, output.ExitRateLimit, "rate_limited")
	if m := meta(t, rows); m["error"] != "rate_limited" {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/applications/2007") != 3 {
		t.Fatalf("429 must use the retry budget, got %d requests", f.count("/applications/2007"))
	}
}

func TestApplicationResolverForbiddenIsFatal(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	f.handle("/applications/2008", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	})
	rows, _, err := run(t, f, "", "application", "get", "2008", "2001")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	if m := meta(t, rows); m["error"] != "forbidden" || m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/applications/2001") != 0 {
		t.Fatal("a resolver 403 ends the run")
	}
}

func TestApplicationScorecards(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	fx := defaultAppFixtures()
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	rows, _, err := run(t, f, "", "application", "scorecards", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows: %v", rows)
	}
	row := rows[0]
	for k, v := range map[string]any{
		"input": "2001", "application_id": float64(2001), "scorecard_id": float64(5001), "interview": "Phone Screen", "interviewer": "Carol Chen",
		"interviewer_id": float64(9001), "is_mine": false,
		"submitted_at": "2026-09-16T12:00:00.000-07:00", "overall_recommendation": "yes", "edited": false,
		"body": "<p>Strong &amp; clear</p><p>Hire</p>", "body_text": "Strong & clear\nHire", "attributes": []any{}, "questions": []any{},
	} {
		if fmt.Sprint(row[k]) != fmt.Sprint(v) {
			t.Errorf("%s: got %v want %v", k, row[k], v)
		}
	}
	if _, ok := row["submitted_at_iso"]; ok {
		t.Error("ISO strings must not gain an _iso sibling")
	}
	assertNoLeak(t, rows)
	// The join reads stages once and every stage's interviews once.
	if f.count("/people/1001/applications/2001/redesign/stages") != 1 || f.count("/application_stages/3001/interviews/redesign") != 1 ||
		f.count("/application_stages/3002/interviews/redesign") != 1 || f.count("/application_stages/3003/interviews/redesign") != 1 {
		t.Fatalf("join requests: %v", f.seen())
	}

	// Zero scorecards is zero rows, a clean trailer, and no join requests.
	before := len(f.seen())
	fx.scorecards = `{"scorecards":[],"awaiting_feedback":[],"candidate_attributes":{"all":[],"by_interviewer":[],"by_stage":[]}}`
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	rows, _, err = run(t, f, "", "application", "scorecards", "2001")
	if err != nil || len(rows) != 1 || meta(t, rows)["error_count"] != nil {
		t.Fatalf("empty: %v %v", rows, err)
	}
	for _, r := range f.seen()[before:] {
		if strings.HasSuffix(r.Path, "/stages") || strings.HasPrefix(r.Path, "/application_stages/") {
			t.Fatalf("zero scorecards must not fetch stages or interviews: %s", r.Path)
		}
	}
}

// appOwnedScorecardsJSON has three scorecards: Carol Chen's (an interviewer
// on the Phone Screen), the session user's, and a transferred one no
// interviewer on this application holds.
const appOwnedScorecardsJSON = `{"scorecards":[
  {"id":5001,"notes":"","interview_name":"Phone Screen","interviewer_name":"Carol Chen","overall_recommendation":"yes","updated_at":"2026-09-16T12:00:00.000-07:00","edited":false,"transferred":false},
  {"id":5002,"notes":"","interview_name":"Phone Screen","interviewer_name":"Alice Adams","overall_recommendation":"no","updated_at":"2026-09-16T13:00:00.000-07:00","edited":false,"transferred":false},
  {"id":5003,"notes":"","interview_name":"Onsite","interviewer_name":"Bob Brown","overall_recommendation":"mixed","updated_at":"2026-09-01T13:00:00.000-07:00","edited":false,"transferred":true}
 ],"awaiting_feedback":[],"candidate_attributes":{"all":[],"by_interviewer":[],"by_stage":[]}}`

// appOwnedPhoneScreenInterviewsJSON gives the session user (testUserID) and
// Carol Chen a scorecard each on the Phone Screen.
var appOwnedPhoneScreenInterviewsJSON = fmt.Sprintf(`[
  {"id":6001,"starts_at":null,"ends_at":null,"hiring_plan_interview_step_id":8001,"location":null,"video_conferencing_provider":null,"name":"Phone Screen","priority":1,
   "take_home_test":false,"status":"COMPLETE","scorecard_only":false,
   "interviewers":[{"id":1,"display_name":"Carol Chen","user_id":9001,"needs_scorecard":false,"scorecard":{"id":5001}},
                   {"id":2,"display_name":"Alice Adams","user_id":%d,"needs_scorecard":false,"scorecard":{"id":5002}},
                   {"id":3,"display_name":"Bob Brown","user_id":9002,"needs_scorecard":true,"scorecard":null}]}
]`, testUserID)

func ownedFixtures() appFixtures {
	fx := defaultAppFixtures()
	fx.scorecards = appOwnedScorecardsJSON
	fx.interviews = map[string]string{"3001": appReviewInterviewsJSON, "3002": appOwnedPhoneScreenInterviewsJSON, "3003": "[]"}
	return fx
}

// ownership returns scorecard id -> (interviewer_id, is_mine) from the rows.
func ownership(t *testing.T, rows []map[string]any) map[float64][2]any {
	t.Helper()
	got := map[float64][2]any{}
	for _, r := range rows {
		id, ok := r["scorecard_id"].(float64)
		if !ok {
			continue
		}
		for _, k := range []string{"interviewer_id", "is_mine"} {
			if _, present := r[k]; !present {
				t.Fatalf("row lacks %s: %v", k, r)
			}
		}
		got[id] = [2]any{r["interviewer_id"], r["is_mine"]}
	}
	return got
}

func TestApplicationScorecardsOwnership(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", ownedFixtures())
	rows, _, err := run(t, f, "", "application", "scorecards", "2001")
	if err != nil {
		t.Fatal(err)
	}
	want := map[float64][2]any{5001: {float64(9001), false}, 5002: {float64(testUserID), true}, 5003: {nil, nil}}
	if got := ownership(t, rows); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if meta(t, rows)["error_count"] != nil {
		t.Fatalf("meta: %v", meta(t, rows))
	}
}

// TestApplicationScorecardsEnvCookieUnknownUser: GREENHOUSE_COOKIE carries
// no identity, so is_mine is null even when interviewer_id is known.
func TestApplicationScorecardsEnvCookieUnknownUser(t *testing.T) {
	isolate(t)
	f := newFakeGreenhouse(t)
	t.Setenv(auth.EnvCookie, "_session_id=live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", ownedFixtures())
	rows, _, err := run(t, f, "", "application", "scorecards", "2001")
	if err != nil {
		t.Fatal(err)
	}
	want := map[float64][2]any{5001: {float64(9001), nil}, 5002: {float64(testUserID), nil}, 5003: {nil, nil}}
	if got := ownership(t, rows); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// TestApplicationScorecardsStageForbidden: a 403 on one stage's interviews
// still prints every scorecard row, with the join nulled, and then ends the
// run as forbidden does on every application command.
func TestApplicationScorecardsStageForbidden(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", ownedFixtures())
	f.handle("/application_stages/3003/interviews/redesign", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	rows, _, err := run(t, f, "", "application", "scorecards", "2001", "2001")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	want := map[float64][2]any{5001: {nil, nil}, 5002: {nil, nil}, 5003: {nil, nil}}
	if got := ownership(t, rows); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if len(rows) != 4 {
		t.Fatalf("three rows and a trailer: %v", rows)
	}
	if m := meta(t, rows); m["error"] != "forbidden" || m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/applications/2001") != 1 {
		t.Fatal("forbidden ends the run")
	}
}

// TestApplicationScorecardsStageParseErrorInline: a stage interviews payload
// that does not parse keeps the scorecard rows (join nulled), adds an
// inline parse_error for the input, and the next input still runs.
func TestApplicationScorecardsStageParseErrorInline(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", ownedFixtures())
	f.handle("/application_stages/3002/interviews/redesign", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html>not json</html>")
	})
	// The second application has its own stage ids so its handlers do not
	// replace the broken one above.
	fx2 := ownedFixtures()
	fx2.stages = strings.NewReplacer("3001", "3011", "3002", "3012", "3003", "3013").Replace(appStagesJSON)
	fx2.interviews = map[string]string{"3011": appReviewInterviewsJSON, "3012": appOwnedPhoneScreenInterviewsJSON, "3013": "[]"}
	serveApplication(f, 2002, 1002, "/people/1002?application_id=2002", fx2)
	rows, _, err := run(t, f, "", "application", "scorecards", "2001", "2002")
	wantExit(t, err, output.ExitGeneral, "")
	if len(rows) != 8 {
		t.Fatalf("3 rows + error + 3 rows + trailer: %v", rows)
	}
	for _, r := range rows[:3] {
		if r["input"] != "2001" || r["interviewer_id"] != nil || r["is_mine"] != nil {
			t.Fatalf("first input's rows must be nulled: %v", r)
		}
	}
	if rows[3]["error"] != "parse_error" || rows[3]["input"] != "2001" {
		t.Fatalf("inline error: %v", rows[3])
	}
	if rows[5]["input"] != "2002" || rows[5]["is_mine"] != true {
		t.Fatalf("second input joined: %v", rows[5])
	}
	if m := meta(t, rows); m["error_count"] != float64(1) || m["error"] != nil {
		t.Fatalf("meta: %v", m)
	}
}

func TestApplicationStages(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	rows, _, err := run(t, f, "", "application", "stages", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows: %v", rows)
	}
	for k, v := range map[string]any{
		"input": "2001", "application_id": float64(2001), "stage_id": float64(3001), "interview_stage_id": float64(7423550006), "stage": "Application Review",
		"order": float64(1), "is_current": false, "app_reviewable": true, "entered_at": "2026-09-14T09:00:00.000-07:00", "exited_at": "2026-09-15T10:00:00.000-07:00",
		"days_in_stage": float64(1), "task_count": float64(1),
		"tasks": "[map[action_time:2026-09-15T10:00:00.000-07:00 name:Review application status:completed type:application_review]]",
	} {
		if fmt.Sprint(rows[0][k]) != fmt.Sprint(v) {
			t.Errorf("%s: got %v want %v", k, rows[0][k], v)
		}
	}
	// Server order, not sorted by order.
	if rows[1]["stage"] != "Offer" || rows[2]["stage"] != "Phone Screen" {
		t.Fatalf("order: %v", rows)
	}
	if rows[2]["is_current"] != true || rows[2]["exited_at"] != nil {
		t.Errorf("row 2: %v", rows[2])
	}
	if rows[1]["entered_at"] != nil || rows[1]["days_in_stage"] != nil || rows[1]["task_count"] != float64(0) || fmt.Sprint(rows[1]["tasks"]) != "[]" {
		t.Errorf("row 1: %v", rows[1])
	}
	assertNoLeak(t, rows)
	if f.count("/application_stages/3001/interviews/redesign") != 0 {
		t.Fatal("stages must not fetch interviews")
	}
}

func TestApplicationInterviews(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	rows, _, err := run(t, f, "", "application", "interviews", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("want 3 interviews + trailer: %v", rows)
	}
	// Stage order, then server order within a stage.
	if rows[0]["stage"] != "Application Review" || rows[1]["interview"] != "Phone Screen" || rows[2]["interview"] != "Hiring Manager Screen" {
		t.Fatalf("order: %v", rows)
	}
	scheduled := rows[1]
	for k, v := range map[string]any{
		"input": "2001", "application_id": float64(2001), "stage": "Phone Screen", "stage_id": float64(3002), "interview_stage_id": float64(7423552006),
		"interview_id": float64(6001), "interview_step_id": float64(8001), "status": "COMPLETE", "scheduled_at": "2026-09-18T10:00:00.000-07:00",
		"ends_at": "2026-09-18T10:30:00.000-07:00", "location": "Zoom", "video_provider": "zoom", "scorecard_submitted": true,
		"take_home_test": false, "scorecard_only": false, "priority": float64(1),
		"interviewers":     "[map[name:Carol Chen needs_scorecard:false scorecard_id:5001 scorecard_submitted:true user_id:9001]]",
		"interview_kit_id": float64(7001),
		// Built from --api-url and the ids, with the person id from the resolver.
		"scorecard_url": f.srv.URL + "/guides/7001/people/1001?application_id=2001#scorecard",
	} {
		if fmt.Sprint(scheduled[k]) != fmt.Sprint(v) {
			t.Errorf("%s: got %v want %v", k, scheduled[k], v)
		}
	}
	unscheduled := rows[2]
	if v, ok := unscheduled["interview_id"]; !ok || v != nil {
		t.Errorf("unscheduled interview_id: %v (present %v)", v, ok)
	}
	if unscheduled["scheduled_at"] != nil || unscheduled["scorecard_submitted"] != false || fmt.Sprint(unscheduled["interviewers"]) != "[]" {
		t.Errorf("unscheduled: %v", unscheduled)
	}
	// A kit id the server omits (rows[0]) or sends as null (rows[2]) is a
	// null interview_kit_id and a null scorecard_url, both keys present.
	for name, row := range map[string]map[string]any{"absent kit id": rows[0], "null kit id": rows[2]} {
		for _, k := range []string{"interview_kit_id", "scorecard_url"} {
			if v, ok := row[k]; !ok || v != nil {
				t.Errorf("%s %s: %v (present %v)", name, k, v, ok)
			}
		}
	}
	// scorecard_url is the one _url key a row may carry (SPEC.md "Privacy").
	// Its value is asserted above, so drop it and hold the rest to the rule.
	for _, row := range rows {
		delete(row, "scorecard_url")
	}
	assertNoLeak(t, rows)
	// Stage paths are walked in server order.
	var walked []string
	for _, r := range f.requests {
		if strings.HasPrefix(r.Path, "/application_stages/") {
			walked = append(walked, r.Path)
		}
	}
	if fmt.Sprint(walked) != "[/application_stages/3001/interviews/redesign /application_stages/3003/interviews/redesign /application_stages/3002/interviews/redesign]" {
		t.Fatalf("walk order: %v", walked)
	}
	for _, stage := range []string{"3001", "3002", "3003"} {
		if f.count("/application_stages/"+stage+"/interviews/redesign") != 1 {
			t.Errorf("stage %s interviews fetched %d times", stage, f.count("/application_stages/"+stage+"/interviews/redesign"))
		}
	}
	if f.count("/applications/2001") != 1 {
		t.Fatal("resolver must run once per input")
	}
}

func TestApplicationActivity(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	fx := defaultAppFixtures()
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	rows, _, err := run(t, f, "", "application", "activity", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows: %v", rows)
	}
	for k, v := range map[string]any{
		"input": "2001", "application_id": float64(2001), "activity_id": float64(7001), "kind": "email", "author": "Carol Chen",
		"created_at": "2026-09-17T08:00:00.000-07:00", "subject": "Interview confirmation", "visibility": "publicly_visible",
		"email_from": "carol@example.com", "email_to": "alice@example.com", "body": "<p>See you &amp; team</p><p>Thanks</p>", "body_text": "See you & team\nThanks",
	} {
		if fmt.Sprint(rows[0][k]) != fmt.Sprint(v) {
			t.Errorf("%s: got %v want %v", k, rows[0][k], v)
		}
	}
	if _, ok := rows[0]["email_cc"]; ok {
		t.Error("empty email_cc must be omitted")
	}
	if _, ok := rows[1]["email_from"]; ok || rows[1]["subject"] != nil || rows[1]["kind"] != "activity" {
		t.Errorf("row 1: %v", rows[1])
	}
	if m := meta(t, rows); m["has_more"] != false {
		t.Fatalf("meta: %v", m)
	}

	// The server's has_more flag surfaces on the trailer.
	fx.activity = strings.Replace(appActivityJSON, `"has_more":false`, `"has_more":true`, 1)
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	rows, _, err = run(t, f, "", "application", "activity", "2001")
	if err != nil {
		t.Fatal(err)
	}
	if m := meta(t, rows); m["has_more"] != true || m["next_cursor"] != nil {
		t.Fatalf("meta: %v", m)
	}
}

func TestApplicationFieldsProjection(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	rows, _, err := run(t, f, "", "--fields", "name,current_stage,nope", "application", "get", "2001", "9")
	wantExit(t, err, output.ExitGeneral, "")
	if fmt.Sprint(rows[0]) != "map[current_stage:Phone Screen input:2001 name:Alice Adams nope:<nil>]" {
		t.Fatalf("row: %v", rows[0])
	}
	if rows[1]["error"] != "application_not_found" || rows[1]["input"] != "9" {
		t.Fatalf("error row must survive --fields: %v", rows[1])
	}
}

func TestApplicationNotAuthed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	// The resolver passes but the session dies before the JSON endpoint.
	f.handle("/people/1001/applications/2001/redesign/candidate_details", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/users/sign_in.json", http.StatusFound)
	})
	rows, _, err := run(t, f, "", "application", "get", "2001", "2001")
	wantExit(t, err, output.ExitAuth, "not_authed")
	if m := meta(t, rows); m["error"] != "not_authed" {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/applications/2001") != 1 {
		t.Fatal("an auth failure ends the run")
	}

	// A dead session at the resolver is the same failure.
	loggedIn(t, f, path, "dead-session")
	rows, _, err = run(t, f, "", "application", "stages", "2001")
	wantExit(t, err, output.ExitAuth, "not_authed")
	if m := meta(t, rows); m["error"] != "not_authed" {
		t.Fatalf("meta: %v", m)
	}
}

func TestApplicationForbiddenIsFatal(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", defaultAppFixtures())
	f.handle("/people/1001/applications/2001/redesign/scorecards", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	rows, _, err := run(t, f, "", "application", "scorecards", "2001", "2001")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	if m := meta(t, rows); m["error"] != "forbidden" || m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/applications/2001") != 1 {
		t.Fatal("forbidden ends the run")
	}
}

func TestApplicationParseErrorInline(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	fx := defaultAppFixtures()
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	fx2 := defaultAppFixtures()
	fx2.stages = `{"somethingElse":[]}`
	serveApplication(f, 2002, 1002, "/people/1002?application_id=2002", fx2)
	f.handle("/people/1001/applications/2001/redesign/activity_feed", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html>not json</html>")
	})
	rows, _, err := run(t, f, "", "application", "stages", "2002", "2001")
	wantExit(t, err, output.ExitGeneral, "")
	if rows[0]["error"] != "parse_error" || rows[0]["input"] != "2002" || rows[1]["stage_id"] != float64(3001) {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
	rows, _, err = run(t, f, "", "application", "activity", "2001")
	wantExit(t, err, output.ExitGeneral, "")
	if rows[0]["error"] != "parse_error" || meta(t, rows)["error_count"] != float64(1) {
		t.Fatalf("html from a json endpoint: %v", rows)
	}
}

func TestApplicationInterviewsStagePathMissing(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	fx := defaultAppFixtures()
	fx.stages = `{"applicationStages":[{"id":3001,"hpis_id":1,"name":"S","order":1,"tasks":[]}]}`
	serveApplication(f, 2001, 1001, "/people/1001?application_id=2001", fx)
	rows, _, err := run(t, f, "", "application", "interviews", "2001")
	wantExit(t, err, output.ExitGeneral, "")
	if rows[0]["error"] != "parse_error" {
		t.Fatalf("a stage without stage_interviews_path is a parse error, got %v", rows)
	}
}
