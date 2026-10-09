package cmd

import (
	"fmt"
	"html"
	"net/http"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/internal/output"
)

// reviewTasksJSON is pipeline_tasks with both review queues, their
// reviewPath carrying the query string the server wrote.
const reviewTasksJSON = `{"reviewableStages":{"stages":[
  {"count":2,"priority":1,"reviewType":"application_review","reviewPath":"/applications/review/app_review?hiring_plan_id=4563558006&interview_stage_id=7423550006","appReviewPermitted":true},
  {"count":1,"priority":2,"reviewType":"hiring_manager_review","reviewPath":"/applications/review/app_review?hiring_plan_id=4563558006&interview_stage_id=7423551006","appReviewPermitted":true}]}}`

// reviewPage renders the ApplicationReview.Wrapper page around props JSON.
func reviewPage(props string) string {
	return `<!DOCTYPE html><html><body><div data-react-class="Header.Nav" data-react-props="{}"></div><div data-react-class="ApplicationReview.Wrapper" data-react-props="` + html.EscapeString(props) + `"></div></body></html>`
}

// serveReview installs pipeline_tasks and the review page, which answers
// byStage[interview_stage_id] (404 for an unknown stage).
func serveReview(f *fakeGreenhouse, tasks string, byStage map[string]string) {
	f.handle("/sdash/4563558006/pipeline_tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, tasks)
	})
	f.handle("/applications/review/app_review", func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
			return
		}
		props, ok := byStage[r.URL.Query().Get("interview_stage_id")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, reviewPage(props))
	})
}

const appReviewProps = `{"hiring_plan":{"id":4563558006},"applications":[
  {"url":"/applications/review/app_review/2001","person_id":1001,"name":"Alice Adams","applied_date":"September 14, 2026","source":"LinkedIn"},
  {"url":"/applications/review/app_review/2002","person_id":1002,"name":"Bob Brown","applied_date":"September 15, 2026","source":{"display":"Referral"}}],
  "totalApplicationsWithFilter":2,"totalApplicationsWithoutFilter":5,"isFilteredView":true}`

const hmReviewProps = `{"applications":[{"url":"/applications/review/app_review/2003"}],"totalApplicationsWithFilter":7}`

func TestReviewListBothStages(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveReview(f, reviewTasksJSON, map[string]string{"7423550006": appReviewProps, "7423551006": hmReviewProps})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("want 3 rows + one trailer, got %v", rows)
	}
	want := []map[string]any{
		{"job_id": float64(4563558006), "review_type": "application_review", "application_id": float64(2001), "person_id": float64(1001), "name": "Alice Adams", "applied_at": "September 14, 2026", "source": "LinkedIn", "position": float64(1), "total": float64(2)},
		{"job_id": float64(4563558006), "review_type": "application_review", "application_id": float64(2002), "person_id": float64(1002), "name": "Bob Brown", "applied_at": "September 15, 2026", "source": "Referral", "position": float64(2), "total": float64(2)},
		{"job_id": float64(4563558006), "review_type": "hiring_manager_review", "application_id": float64(2003), "position": float64(1), "total": float64(7)},
	}
	for i, w := range want {
		if fmt.Sprint(rows[i]) != fmt.Sprint(w) {
			t.Errorf("row %d:\n got %v\nwant %v", i, rows[i], w)
		}
	}
	for _, k := range []string{"person_id", "name", "applied_at", "source"} {
		if _, ok := rows[2][k]; ok {
			t.Errorf("url-only entry must omit %s", k)
		}
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta: %v", m)
	}
	// The queue request carries reviewPath's own query string.
	var seen []string
	for _, r := range f.requests {
		if r.Path == "/applications/review/app_review" {
			seen = append(seen, r.Query.Encode())
			if r.XHR != "" {
				t.Fatal("review page is a page fetch, not an XHR")
			}
		}
	}
	if fmt.Sprint(seen) != "[hiring_plan_id=4563558006&interview_stage_id=7423550006 hiring_plan_id=4563558006&interview_stage_id=7423551006]" {
		t.Fatalf("queries: %v", seen)
	}
}

func TestReviewListStageFilter(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveReview(f, reviewTasksJSON, map[string]string{"7423550006": appReviewProps, "7423551006": hmReviewProps})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006", "--stage", "hiring_manager_review")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["application_id"] != float64(2003) || rows[0]["review_type"] != "hiring_manager_review" {
		t.Fatalf("rows: %v", rows)
	}
	if f.count("/applications/review/app_review") != 1 {
		t.Fatal("only the requested queue is fetched")
	}
	_, _, err = run(t, f, "", "review", "list", "--job", "4563558006", "--stage", "bogus")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
	if f.count("/sdash/4563558006/pipeline_tasks") != 1 {
		t.Fatal("rejected flags must not reach the network")
	}
}

func TestReviewListNoMatchingStage(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	// Only application_review is reviewable on this job.
	serveReview(f, `{"reviewableStages":{"stages":[{"count":2,"priority":1,"reviewType":"application_review","reviewPath":"/applications/review/app_review?hiring_plan_id=4563558006&interview_stage_id=7423550006","appReviewPermitted":true}]}}`,
		map[string]string{"7423550006": appReviewProps})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006", "--stage", "hiring_manager_review")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || meta(t, rows)["has_more"] != false {
		t.Fatalf("rows: %v", rows)
	}
	if f.count("/applications/review/app_review") != 0 {
		t.Fatal("no queue to fetch")
	}

	// No reviewable stages at all, no filter.
	serveReview(f, `{"reviewableStages":{"stages":[]}}`, nil)
	rows, _, err = run(t, f, "", "review", "list", "--job", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
}

func TestReviewListEmptyQueue(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveReview(f, reviewTasksJSON, map[string]string{
		"7423550006": `{"applications":[],"totalApplicationsWithFilter":0}`,
		"7423551006": `{"applications":[],"totalApplicationsWithFilter":0}`,
	})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || meta(t, rows)["has_more"] != false {
		t.Fatalf("rows: %v", rows)
	}
}

func TestReviewListParseError(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveReview(f, reviewTasksJSON, nil)
	f.handle("/applications/review/app_review", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><div data-react-class="Other.Thing" data-react-props="{}"></div></body></html>`)
	})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006")
	wantExit(t, err, output.ExitGeneral, "parse_error")
	if m := meta(t, rows); m["error"] != "parse_error" {
		t.Fatalf("meta: %v", m)
	}
}

func TestReviewListPropsWithoutApplications(t *testing.T) {
	for _, props := range []string{`{}`, `{"applications":[]}`, `{"totalApplicationsWithFilter":0}`} {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		serveReview(f, reviewTasksJSON, map[string]string{"7423550006": props, "7423551006": props})
		rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006")
		wantExit(t, err, output.ExitGeneral, "parse_error")
		if m := meta(t, rows); m["error"] != "parse_error" {
			t.Fatalf("%s: a queue page missing its fields is never an empty queue: %v", props, m)
		}
	}
}

func TestReviewListNotAuthed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "dead-session")
	serveReview(f, reviewTasksJSON, map[string]string{"7423550006": appReviewProps})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006")
	wantExit(t, err, output.ExitAuth, "not_authed")
	if m := meta(t, rows); m["error"] != "not_authed" {
		t.Fatalf("meta: %v", m)
	}
}

func TestReviewListJobNotFound(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	rows, _, err := run(t, f, "", "review", "list", "--job", "1")
	oErr := wantExit(t, err, output.ExitGeneral, "job_not_found")
	if oErr.Input != "1" {
		t.Fatalf("err: %+v", oErr)
	}
	if m := meta(t, rows); m["error"] != "job_not_found" {
		t.Fatalf("meta: %v", m)
	}
	_, _, err = run(t, f, "", "review", "list", "--job", "abc")
	wantExit(t, err, output.ExitGeneral, "invalid_job_id")
}

func TestReviewListForbiddenQueue(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveReview(f, reviewTasksJSON, map[string]string{"7423550006": appReviewProps})
	f.handle("/applications/review/app_review", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("interview_stage_id") == "7423551006" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, reviewPage(appReviewProps))
	})
	rows, _, err := run(t, f, "", "review", "list", "--job", "4563558006")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	// The first queue's rows are on stdout; the trailer names the failure.
	if len(rows) != 3 || rows[0]["application_id"] != float64(2001) {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["error"] != "forbidden" {
		t.Fatalf("meta: %v", m)
	}
}
