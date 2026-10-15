package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// jobsJSON renders an /alljobs/list body with n synthetic jobs starting at
// id firstID and the given total_count.
func jobsJSON(firstID, n, total int) string {
	var jobs []string
	for i := 0; i < n; i++ {
		jobs = append(jobs, fmt.Sprintf(`{"id":%d,"name":"Example Engineer %d","href":"/sdash/%d","requisition_id":"REQ-%d","department_name":"Example Dept","location":"Remote","active_candidates":3,"active_candidates_path":"/p","new_candidates":1,"new_candidates_path":"/n","days_open":12,"is_template":false,"approval_pending":false,"following":true,"job_tags":["tag-a"],"role_tags":[],"follow_path":"/f","unfollow_path":"/u","can_follow":true}`, firstID+i, firstID+i, firstID+i, firstID+i))
	}
	return fmt.Sprintf(`{"status":"success","total_count":%d,"jobs":[%s]}`, total, strings.Join(jobs, ","))
}

// serveJobPages installs /alljobs/list serving pages[i] for page i+1 and 404
// beyond, and records showing=.
func serveJobPages(f *fakeGreenhouse, pages ...string) {
	f.handle("/alljobs/list", func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			http.Redirect(w, r, "/users/sign_in.json", http.StatusFound)
			return
		}
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			fmt.Sscanf(p, "%d", &page)
		}
		if page < 1 || page > len(pages) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, pages[page-1])
	})
}

func TestJobListStatusFilter(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "open"},
		{[]string{"--status", "closed"}, "closed"},
		{[]string{"--status", "all"}, "all"},
		{[]string{"--status", "draft"}, "draft"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveJobPages(f, jobsJSON(100, 2, 2))
			rows, _, err := run(t, f, "", append([]string{"job", "list"}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			last := f.last()
			if last.Query.Get("showing") != tc.want {
				t.Fatalf("showing=%q want %q", last.Query.Get("showing"), tc.want)
			}
			if last.XHR != "XMLHttpRequest" {
				t.Fatalf("missing XHR header")
			}
			if len(rows) != 3 {
				t.Fatalf("rows: %v", rows)
			}
			if rows[0]["id"] != float64(100) || rows[0]["name"] != "Example Engineer 100" || rows[0]["department"] != "Example Dept" {
				t.Fatalf("row: %v", rows[0])
			}
			// url is built from --api-url (the fake's address), never from href.
			if rows[0]["url"] != f.srv.URL+"/sdash/100" || rows[1]["url"] != f.srv.URL+"/sdash/101" {
				t.Fatalf("url: %v %v", rows[0]["url"], rows[1]["url"])
			}
			for _, k := range []string{"href", "department_name", "follow_path", "active_candidates_path"} {
				if _, ok := rows[0][k]; ok {
					t.Fatalf("leaked raw field %s", k)
				}
			}
			m := meta(t, rows)
			if m["has_more"] != false || m["next_cursor"] != nil {
				t.Fatalf("meta: %v", m)
			}
		})
	}
}

func TestJobListInvalidStatus(t *testing.T) {
	isolate(t)
	f := newFakeGreenhouse(t)
	_, _, err := run(t, f, "", "job", "list", "--status", "bogus")
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("want kong's enum error naming the value, got %v", err)
	}
	if f.count("/alljobs/list") != 0 {
		t.Fatal("rejected flags must not reach the network")
	}
}

func TestJobListLimitRejected(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 2, 2))
	for _, limit := range []string{"5", "0"} {
		_, _, err := run(t, f, "", "job", "list", "--limit", limit)
		wantExit(t, err, output.ExitGeneral, "invalid_flags")
	}
	if f.count("/alljobs/list") != 0 {
		t.Fatal("rejected flags must not reach the network")
	}
}

func TestJobListCursorWithAll(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 2, 5), jobsJSON(200, 2, 5), jobsJSON(300, 1, 5), `{"status":"success","total_count":30,"jobs":[]}`)
	rows, _, err := run(t, f, "", "job", "list", "--cursor", "2", "--all")
	if err != nil {
		t.Fatal(err)
	}
	// Pages 2 and 3; page 3 is shorter than page 2 so page 4 is never asked for.
	if len(rows) != 4 || rows[0]["id"] != float64(200) || rows[2]["id"] != float64(300) {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != false {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/alljobs/list") != 2 {
		t.Fatalf("requests: %d", f.count("/alljobs/list"))
	}
}

func TestJobListRateLimited(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/alljobs/list", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	rows, _, err := run(t, f, "", "job", "list")
	wantExit(t, err, output.ExitRateLimit, "rate_limited")
	if m := meta(t, rows); m["error"] != "rate_limited" || m["next_cursor"] != "1" {
		t.Fatalf("meta: %v", m)
	}
}

func TestJobListFirstPageHasMore(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 2, 5), jobsJSON(200, 2, 5))
	rows, _, err := run(t, f, "", "job", "list")
	if err != nil {
		t.Fatal(err)
	}
	m := meta(t, rows)
	if m["has_more"] != true || m["next_cursor"] != "2" {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/alljobs/list") != 1 {
		t.Fatal("one page per call without --all")
	}
}

func TestJobListAllStopsOnEmptyPage(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	// Page 1: 2 rows, honest total 5. Page 2: 2 rows. Page 3: empty with a
	// bogus total_count, like the live tenant. Page 4 would 404.
	serveJobPages(f, jobsJSON(100, 2, 5), jobsJSON(200, 2, 5), `{"status":"success","total_count":30,"jobs":[]}`, jobsJSON(900, 1, 1))
	rows, _, err := run(t, f, "", "job", "list", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("want 4 jobs + trailer, got %d: %v", len(rows), rows)
	}
	if rows[2]["id"] != float64(200) {
		t.Fatalf("page 2 rows missing: %v", rows)
	}
	m := meta(t, rows)
	if m["has_more"] != false || m["next_cursor"] != nil {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/alljobs/list") != 3 {
		t.Fatalf("want 3 requests (stop on first empty page), got %d", f.count("/alljobs/list"))
	}
}

func TestJobListAllStopsOnShorterPage(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 3, 4), jobsJSON(200, 1, 30))
	rows, _, err := run(t, f, "", "job", "list", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != false {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/alljobs/list") != 2 {
		t.Fatalf("requests: %d", f.count("/alljobs/list"))
	}
}

func TestJobListFirstPageCoversTotal(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 18, 18), `{"status":"success","total_count":30,"jobs":[]}`)
	rows, _, err := run(t, f, "", "job", "list", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if f.count("/alljobs/list") != 1 {
		t.Fatalf("page 1 covered total_count; want 1 request, got %d", f.count("/alljobs/list"))
	}
	if m := meta(t, rows); m["has_more"] != false {
		t.Fatalf("meta: %v", m)
	}
}

func TestJobListCursor(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 2, 3), jobsJSON(200, 1, 30))
	rows, _, err := run(t, f, "", "job", "list", "--cursor", "2")
	if err != nil {
		t.Fatal(err)
	}
	if f.last().Query.Get("page") != "2" {
		t.Fatalf("page=%q", f.last().Query.Get("page"))
	}
	if len(rows) != 2 || rows[0]["id"] != float64(200) {
		t.Fatalf("rows: %v", rows)
	}
	// A later page has no honest total_count and no previous page to
	// compare with, so a non-empty page is reported as possibly continuing.
	if m := meta(t, rows); m["has_more"] != true || m["next_cursor"] != "3" {
		t.Fatalf("meta: %v", m)
	}

	_, _, err = run(t, f, "", "job", "list", "--cursor", "zero")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
	_, _, err = run(t, f, "", "job", "list", "--cursor", "0")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
}

func TestJobListEmpty(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, `{"status":"success","total_count":0,"jobs":[]}`)
	rows, _, err := run(t, f, "", "job", "list", "--status", "draft")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || meta(t, rows)["has_more"] != false {
		t.Fatalf("rows: %v", rows)
	}
}

func TestJobListNotAuthed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "dead-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	rows, _, err := run(t, f, "", "job", "list")
	wantExit(t, err, output.ExitAuth, "not_authed")
	m := meta(t, rows)
	if m["error"] != "not_authed" || m["has_more"] != true {
		t.Fatalf("trailer must flag the incomplete walk: %v", m)
	}
}

func TestJobListErrorMidWalk(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/alljobs/list", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, jobsJSON(100, 2, 10))
	})
	rows, _, err := run(t, f, "", "job", "list", "--all")
	wantExit(t, err, output.ExitGeneral, "http_error")
	m := meta(t, rows)
	if len(rows) != 3 || m["error"] != "http_error" || m["next_cursor"] != "2" || m["has_more"] != true {
		t.Fatalf("rows: %v", rows)
	}
}

func TestJobListParseError(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/alljobs/list", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><body>not json</body></html>")
	})
	_, _, err := run(t, f, "", "job", "list")
	wantExit(t, err, output.ExitGeneral, "parse_error")
}

func TestJobListFields(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	rows, _, err := run(t, f, "", "--fields", "id,name,nope", "job", "list")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 3 || rows[0]["id"] != float64(100) || rows[0]["name"] == nil {
		t.Fatalf("row: %v", rows[0])
	}
	if v, ok := rows[0]["nope"]; !ok || v != nil {
		t.Fatalf("missing requested field should be null: %v", rows[0])
	}
}

func TestJobListFieldsURL(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	rows, _, err := run(t, f, "", "--fields", "id,url", "job", "list")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 2 || rows[0]["id"] != float64(100) || rows[0]["url"] != f.srv.URL+"/sdash/100" {
		t.Fatalf("row: %v", rows[0])
	}
}

const stagesJSON = `{"status":"success","stages":[
 {"name":"Application Review","count":5,"path":"/p1","isAppReviewable":true,"appReviewPermitted":true,"appReviewPath":"/applications/review/app_review?hiring_plan_id=4563558006&interview_stage_id=7423550006"},
 {"name":"Preliminary Phone Screen","count":8,"path":"/p2","isAppReviewable":false,"appReviewPermitted":false,"appReviewPath":null},
 {"name":"Hiring Manager Review","count":0,"path":"/p3","isAppReviewable":true,"appReviewPermitted":false,"appReviewPath":"/applications/review/app_review?hiring_plan_id=4563558006&interview_stage_id=7423551006"}]}`

const tasksJSON = `{
  "alerts":{"alerts":[],"totalCount":0,"viewAllPath":"/alerts"},
  "reviewableStages":{"stages":[
    {"count":5,"priority":1,"reviewType":"application_review","reviewPath":"/r1","appReviewPermitted":true},
    {"count":2,"priority":2,"reviewType":"hiring_manager_review","reviewPath":"/r2","appReviewPermitted":true}]},
  "needsDecision":{"allDecisionCount":3,"allDecisionPath":"/d","myDecisionCount":1,"myDecisionPath":"/d?me"},
  "formsToSend":{"forms":[{"name":"Example Form","id":7,"stage_name":"Offer","count":2}],"count":2},
  "needsInterview":{"allInterviewCount":4,"allInterviewPath":"/i","myInterviewCount":2,"myInterviewPath":"/i?me"},
  "interviewsToday":{"count":1,"interviews":[],"viewAllPath":"/t"},
  "scorecards":{"count":6,"scorecards":[],"allScorecardsPath":"/s"},
  "takeHomeTestsToBeSent":{"label":"x","count":1,"viewAllPath":"/a"},
  "takeHomeTestsToBeGraded":{"label":"y","count":0,"viewAllPath":"/b"},
  "offers":{"count":1}
}`

// serveJob installs the pipeline endpoints for one job id.
func serveJob(f *fakeGreenhouse, jobID string) {
	f.handle("/sdash/"+jobID+"/stages_for_pipeline", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, stagesJSON)
	})
	f.handle("/sdash/"+jobID+"/pipeline_tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, tasksJSON)
	})
}

func TestJobPipeline(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJob(f, "4563558006")
	rows, _, err := run(t, f, "", "job", "pipeline", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows: %v", rows)
	}
	want := []map[string]any{
		{"input": "4563558006", "job_id": float64(4563558006), "stage": "Application Review", "order": float64(1), "count": float64(5), "reviewable": true, "review_permitted": true, "interview_stage_id": float64(7423550006)},
		{"input": "4563558006", "job_id": float64(4563558006), "stage": "Preliminary Phone Screen", "order": float64(2), "count": float64(8), "reviewable": false, "review_permitted": false},
		{"input": "4563558006", "job_id": float64(4563558006), "stage": "Hiring Manager Review", "order": float64(3), "count": float64(0), "reviewable": true, "review_permitted": false, "interview_stage_id": float64(7423551006)},
	}
	for i, w := range want {
		if fmt.Sprint(rows[i]) != fmt.Sprint(w) {
			t.Errorf("row %d:\n got %v\nwant %v", i, rows[i], w)
		}
	}
	if _, ok := rows[1]["interview_stage_id"]; ok {
		t.Fatal("non-reviewable stage must omit interview_stage_id")
	}
	m := meta(t, rows)
	if m["has_more"] != false || m["error_count"] != nil {
		t.Fatalf("meta: %v", m)
	}
}

func TestJobTasks(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJob(f, "4563558006")
	rows, _, err := run(t, f, "", "job", "tasks", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows: %v", rows)
	}
	r := rows[0]
	for k, v := range map[string]any{
		"input": "4563558006", "job_id": float64(4563558006),
		"application_review_count": float64(5), "hiring_manager_review_count": float64(2),
		"needs_decision_all": float64(3), "needs_decision_mine": float64(1),
		"needs_interview_all": float64(4), "needs_interview_mine": float64(2),
		"interviews_today": float64(1), "scorecards_due": float64(6), "forms_to_send": float64(2),
		"take_home_to_send": float64(1), "take_home_to_grade": float64(0),
		"offers_count": float64(1), "alerts_count": float64(0),
	} {
		if r[k] != v {
			t.Errorf("%s: got %v want %v", k, r[k], v)
		}
	}
	forms, _ := json.Marshal(r["forms"])
	if string(forms) != `[{"count":2,"name":"Example Form","stage":"Offer"}]` {
		t.Errorf("forms: %s", forms)
	}
	for _, k := range []string{"offers", "alerts", "reviewableStages"} {
		if _, ok := r[k]; ok {
			t.Errorf("raw %s leaked", k)
		}
	}
}

func TestJobInfoNotFound(t *testing.T) {
	for _, verb := range []string{"pipeline", "tasks"} {
		t.Run(verb, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			rows, _, err := run(t, f, "", "job", verb, "1")
			wantExit(t, err, output.ExitGeneral, "")
			if len(rows) != 2 || rows[0]["error"] != "job_not_found" || rows[0]["input"] != "1" {
				t.Fatalf("rows: %v", rows)
			}
			if m := meta(t, rows); m["error_count"] != float64(1) || m["error"] != nil {
				t.Fatalf("meta: %v", m)
			}
		})
	}
}

func TestJobInfoMixed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJob(f, "10")
	serveJob(f, "30")
	f.handle("/sdash/40/stages_for_pipeline", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	rows, _, err := run(t, f, "", "job", "pipeline", "10", "abc", "30", "40")
	wantExit(t, err, output.ExitGeneral, "")
	// 3 stages for 10, one error for abc, 3 stages for 30, one forbidden for 40, trailer.
	if len(rows) != 9 {
		t.Fatalf("got %d rows: %v", len(rows), rows)
	}
	if rows[3]["error"] != "invalid_job_id" || rows[3]["input"] != "abc" {
		t.Fatalf("row 3: %v", rows[3])
	}
	if rows[4]["input"] != "30" || rows[4]["job_id"] != float64(30) {
		t.Fatalf("row 4: %v", rows[4])
	}
	if rows[7]["error"] != "forbidden" || rows[7]["input"] != "40" {
		t.Fatalf("row 7: %v", rows[7])
	}
	if m := meta(t, rows); m["error_count"] != float64(2) {
		t.Fatalf("meta: %v", m)
	}
	// Non-numeric input never reaches the network.
	for _, r := range f.requests {
		if strings.Contains(r.Path, "abc") {
			t.Fatal("non-numeric id was sent to the server")
		}
	}
}

func TestJobInfoFields(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJob(f, "10")
	rows, _, err := run(t, f, "", "--fields", "stage,count", "job", "pipeline", "10", "2")
	wantExit(t, err, output.ExitGeneral, "")
	if len(rows[0]) != 3 || rows[0]["input"] != "10" || rows[0]["stage"] == nil || rows[0]["count"] == nil {
		t.Fatalf("row: %v", rows[0])
	}
	if rows[3]["error"] != "job_not_found" || rows[3]["input"] != "2" {
		t.Fatalf("error row must survive --fields: %v", rows[3])
	}
}

func TestJobInfoRateLimited(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJob(f, "10")
	f.handle("/sdash/20/stages_for_pipeline", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	rows, _, err := run(t, f, "", "job", "pipeline", "10", "20", "10")
	wantExit(t, err, output.ExitRateLimit, "rate_limited")
	if len(rows) != 4 || rows[2]["input"] != "10" {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["error"] != "rate_limited" || m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/sdash/10/stages_for_pipeline") != 1 {
		t.Fatal("run must end at the rate limit")
	}
}

func TestJobInfoTimeoutEndsRun(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/sdash/10/pipeline_tasks", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	rows, _, err := run(t, f, "", "--timeout", "50ms", "job", "tasks", "10", "10", "10")
	wantExit(t, err, output.ExitGeneral, "timeout")
	if len(rows) != 1 {
		t.Fatalf("timeout must end the run, not become one inline row per input: %v", rows)
	}
	if m := meta(t, rows); m["error"] != "timeout" || m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
}

func TestJobInfoNotAuthed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJob(f, "10")
	f.handle("/sdash/20/pipeline_tasks", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.test/users/sign_in.json", http.StatusFound)
	})
	rows, _, err := run(t, f, "", "job", "tasks", "10", "20", "10")
	wantExit(t, err, output.ExitAuth, "not_authed")
	// One good row, then the fatal trailer; the third input is never fetched.
	if len(rows) != 2 || rows[0]["input"] != "10" {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["error"] != "not_authed" || m["error_count"] != float64(1) {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/sdash/10/pipeline_tasks") != 1 {
		t.Fatal("walk must stop at the auth failure")
	}
}
