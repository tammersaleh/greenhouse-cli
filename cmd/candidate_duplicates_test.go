package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// serveCandidateStatuses installs /plans/<job>/candidates serving one page
// set per stage_status_id (the --status filter) and the empty page for a
// status not listed.
func serveCandidateStatuses(f *fakeGreenhouse, jobID string, byStatus map[string][]string) {
	f.handle("/plans/"+jobID+"/candidates", func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
			return
		}
		pages := byStatus[r.URL.Query().Get("stage_status_id")]
		if pages == nil {
			pages = []string{candidatesHTML(nil)}
		}
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			fmt.Sscanf(p, "%d", &page)
		}
		if page < 1 || page > len(pages) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, pages[page-1])
	})
}

// serveAlerts installs the alerts endpoint for person/app, answering body.
func serveAlerts(f *fakeGreenhouse, personID, appID int, body string) {
	f.handle(fmt.Sprintf("/people/%d/applications/%d/redesign/alerts", personID, appID), func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	})
}

// serveMergeModal installs the merge modal for person/app naming primary
// and secondary.
func serveMergeModal(f *fakeGreenhouse, personID, appID, primary, secondary int) {
	f.handle(fmt.Sprintf("/people/%d/applications/%d/redesign/merge_modal", personID, appID), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"potentialPrimaryPerson":{"label":"LABEL-MARKER","value":%d},"secondaryPerson":{"label":"LABEL-MARKER","value":%d},"duplicatePersonOptionsPath":"/people/%d/redesign/merge_search_results","cardDetailsPath":"/people/redesign/duplicate_card_details"}`, primary, secondary, secondary)
	})
}

const noDuplicate = `{"alerts":{"dwellTime":[],"duplicate":null}}`

func phoneDuplicate(extra string) string {
	return `{"alerts":{"dwellTime":[{"name":"DWELL-MARKER","profilePath":"/people/1002?application=2002","stageName":"DWELL-STAGE-MARKER","dwellTime":5}],"duplicate":{"same_email":false,"same_name":true,"same_phone":true,"same_linkedin":false,"additional_message":"` + extra + `"}}}`
}

// twoJobs is the default fixture: Alice on both jobs, Bob on the first,
// Carol on the second.
func twoJobs(f *fakeGreenhouse) {
	serveJobPages(f, jobsJSON(100, 2, 2))
	serveCandidateStatuses(f, "100", map[string][]string{"4000005006": {candidatesHTML([]string{
		candidateRow(1001, 2001, "Alice Adams", "Example Corp", activeStatus("Application Review", "Awaiting review")),
		candidateRow(1002, 2002, "Bob Brown", "Example Labs", activeStatus("Preliminary Phone Screen", "Interview scheduled")),
	})}})
	serveCandidateStatuses(f, "101", map[string][]string{"4000005006": {candidatesHTML([]string{
		candidateRow(1003, 2003, "Carol Chen", "", activeStatus("Offer", "")),
		candidateRow(1001, 2004, "Alice Adams", "Example Corp", activeStatus("Onsite", "Needs decision")),
	})}})
}

func TestCandidateDuplicatesDefault(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	rows, stderr, err := run(t, f, "", "candidate", "duplicates")
	if err != nil {
		t.Fatal(err, stderr)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	want := map[string]any{
		"person_ids": []any{float64(1001)},
		"matches":    []any{"same_person"},
		"applications": []any{
			map[string]any{"person_id": float64(1001), "application_id": float64(2001), "job_id": float64(100), "job_name": "Example Engineer 100", "stage": "Application Review", "status_text": "Awaiting review", "url": f.srv.URL + "/people/1001?application_id=2001"},
			map[string]any{"person_id": float64(1001), "application_id": float64(2004), "job_id": float64(101), "job_name": "Example Engineer 101", "stage": "Onsite", "status_text": "Needs decision", "url": f.srv.URL + "/people/1001?application_id=2004"},
		},
		"url": f.srv.URL + "/people/1001",
	}
	if !reflect.DeepEqual(rows[0], want) {
		t.Fatalf("row\n got %v\nwant %v", rows[0], want)
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
	// Request shape: the open job list once, one active page per job, no alerts.
	var paths []string
	for _, r := range f.seen() {
		paths = append(paths, r.Path+"?"+r.Query.Encode())
	}
	wantPaths := []string{
		"/alljobs/list?showing=open",
		"/plans/100/candidates?hiring_plan_id=100&sort=last_activity+desc&stage_status_id=4000005006&type=all",
		"/plans/101/candidates?hiring_plan_id=101&sort=last_activity+desc&stage_status_id=4000005006&type=all",
	}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("requests %v", paths)
	}
	if stderr != "" {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestCandidateDuplicatesExplicitJobs(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	// Job 300 is not on the list: swept anyway, with an empty job_name.
	serveCandidateStatuses(f, "300", map[string][]string{"4000005006": {candidatesHTML([]string{
		candidateRow(1002, 2030, "Bob Brown", "", activeStatus("Offer", "")),
	})}})
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--job", "300", "--job", "100")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	apps := rows[0]["applications"].([]any)
	if rows[0]["person_ids"].([]any)[0] != float64(1002) || len(apps) != 2 {
		t.Fatalf("row %v", rows[0])
	}
	if apps[0].(map[string]any)["job_name"] != "" || apps[1].(map[string]any)["job_name"] != "Example Engineer 100" {
		t.Fatalf("job names %v", apps)
	}
	var paths []string
	for _, r := range f.seen() {
		paths = append(paths, r.Path+"?"+r.Query.Get("showing")+r.Query.Get("hiring_plan_id"))
	}
	wantPaths := []string{"/alljobs/list?all", "/plans/300/candidates?300", "/plans/100/candidates?100"}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("requests %v", paths)
	}
}

func TestCandidateDuplicatesStatusAll(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	active := candidatesHTML([]string{candidateRow(1001, 2001, "Alice Adams", "", activeStatus("Offer", ""))})
	rejected := candidatesHTML([]string{candidateRow(1001, 2002, "Alice Adams", "", rejectedStatus("Sep 30, 2026", "Onsite"))})
	// The hired sweep repeats an application already seen: counted once.
	hired := candidatesHTML([]string{candidateRow(1001, 2001, "Alice Adams", "", activeStatus("Offer", ""))})
	serveCandidateStatuses(f, "100", map[string][]string{"4000005006": {active}, "4000000006": {rejected}, "4000003006": {hired}})

	rows, _, err := run(t, f, "", "candidate", "duplicates")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("active-only sweep must not see the rejected application: %v", rows)
	}

	rows, _, err = run(t, f, "", "candidate", "duplicates", "--status", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	apps := rows[0]["applications"].([]any)
	if len(apps) != 2 || apps[1].(map[string]any)["status_text"] != "Rejected Sep 30, 2026" {
		t.Fatalf("applications %v", apps)
	}
	statuses := map[string]int{}
	for _, r := range f.seen() {
		if r.Path == "/plans/100/candidates" {
			statuses[r.Query.Get("stage_status_id")]++
		}
	}
	if !reflect.DeepEqual(statuses, map[string]int{"4000005006": 2, "4000000006": 1, "4000003006": 1}) {
		t.Fatalf("status sweeps %v", statuses)
	}
}

func TestCandidateDuplicatesStatusRejectedNotAccepted(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	_, _, err := run(t, f, "", "candidate", "duplicates", "--status", "rejected")
	var oErr *output.Error
	if err == nil || errors.As(err, &oErr) || !strings.Contains(err.Error(), "--status") || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("want kong's enum error naming the flag and the value, got %v", err)
	}
	if len(f.seen()) != 0 {
		t.Fatal("no request before flag validation")
	}
}

func TestCandidateDuplicatesPagingFlagsRejected(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	for _, flag := range [][]string{{"--all"}, {"--cursor", "2"}, {"--limit", "5"}} {
		_, _, err := run(t, f, "", append([]string{"candidate", "duplicates"}, flag...)...)
		var oErr *output.Error
		if err == nil || errors.As(err, &oErr) || !strings.Contains(err.Error(), flag[0]) {
			t.Fatalf("%v: want kong's unknown flag error, got %v", flag, err)
		}
	}
	if len(f.seen()) != 0 {
		t.Fatal("rejected flags must not reach the network")
	}
}

func TestCandidateDuplicatesRepeatedJobSweptOnce(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--job", "100", "--job", "101", "--job", "100")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || f.count("/plans/100/candidates") != 1 {
		t.Fatalf("rows %d, job 100 fetched %d times", len(rows), f.count("/plans/100/candidates"))
	}
}

func TestCandidateDuplicatesWalksPages(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	p1 := candidatesHTML([]string{candidateRow(1001, 2001, "Alice Adams", "", activeStatus("Offer", ""))}, 1, 2)
	p2 := candidatesHTML([]string{candidateRow(1001, 2002, "Alice Adams", "", activeStatus("Onsite", ""))}, 1, 2)
	serveCandidateStatuses(f, "100", map[string][]string{"4000005006": {p1, p2}})
	rows, _, err := run(t, f, "", "candidate", "duplicates")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(rows[0]["applications"].([]any)) != 2 {
		t.Fatalf("rows %v", rows)
	}
	if f.count("/plans/100/candidates") != 2 {
		t.Fatalf("pages fetched %d", f.count("/plans/100/candidates"))
	}
}

func TestCandidateDuplicatesNoDuplicates(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	serveCandidateStatuses(f, "100", map[string][]string{"4000005006": {candidatesHTML(threeCandidates)}})
	rows, _, err := run(t, f, "", "candidate", "duplicates")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != false {
		t.Fatalf("meta %v", m)
	}
}

func TestCandidateDuplicatesCrossPerson(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	serveAlerts(f, 1001, 2001, noDuplicate)
	serveAlerts(f, 1002, 2002, phoneDuplicate("Bob Brown may be a duplicate."))
	serveAlerts(f, 1003, 2003, phoneDuplicate(""))
	serveMergeModal(f, 1002, 2002, 1003, 1002)
	serveMergeModal(f, 1003, 2003, 1003, 1002)

	rows, stderr, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
	if err != nil {
		t.Fatal(err, stderr)
	}
	if len(rows) != 3 {
		t.Fatalf("rows %v", rows)
	}
	if !reflect.DeepEqual(rows[0]["matches"], []any{"same_person"}) {
		t.Fatalf("same_person rows come first: %v", rows[0])
	}
	want := map[string]any{
		"person_ids": []any{float64(1002), float64(1003)},
		"matches":    []any{"same_name", "same_phone"},
		"applications": []any{
			map[string]any{"person_id": float64(1002), "application_id": float64(2002), "job_id": float64(100), "job_name": "Example Engineer 100", "stage": "Preliminary Phone Screen", "status_text": "Interview scheduled", "url": f.srv.URL + "/people/1002?application_id=2002"},
			map[string]any{"person_id": float64(1003), "application_id": float64(2003), "job_id": float64(101), "job_name": "Example Engineer 101", "stage": "Offer", "status_text": "", "url": f.srv.URL + "/people/1003?application_id=2003"},
		},
		"url": f.srv.URL + "/people/1002",
	}
	if !reflect.DeepEqual(rows[1], want) {
		t.Fatalf("row\n got %v\nwant %v", rows[1], want)
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
	// One alerts call per person, using the first swept application; the
	// merge modal only for flagged persons; the pair reported once.
	var alerts, merges []string
	for _, r := range f.seen() {
		switch {
		case strings.HasSuffix(r.Path, "/alerts"):
			alerts = append(alerts, r.Path)
		case strings.HasSuffix(r.Path, "/merge_modal"):
			merges = append(merges, r.Path)
		}
	}
	if !reflect.DeepEqual(alerts, []string{"/people/1001/applications/2001/redesign/alerts", "/people/1002/applications/2002/redesign/alerts", "/people/1003/applications/2003/redesign/alerts"}) {
		t.Fatalf("alerts %v", alerts)
	}
	if !reflect.DeepEqual(merges, []string{"/people/1002/applications/2002/redesign/merge_modal", "/people/1003/applications/2003/redesign/merge_modal"}) {
		t.Fatalf("merges %v", merges)
	}
	// Nothing from the labels, dwell entries, or the message leaks into
	// stdout or stderr.
	all := fmt.Sprint(rows) + stderr
	for _, leak := range []string{"may be a duplicate", "profilePath", "LABEL-MARKER", "DWELL-MARKER", "DWELL-STAGE-MARKER"} {
		if strings.Contains(all, leak) {
			t.Fatalf("leaked %q: %s", leak, all)
		}
	}
}

func TestCandidateDuplicatesCrossPersonCounterpartOutsideSweep(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 1, 1))
	serveCandidateStatuses(f, "100", map[string][]string{"4000005006": {candidatesHTML([]string{
		candidateRow(1002, 2002, "Bob Brown", "", activeStatus("Offer", "")),
	})}})
	serveAlerts(f, 1002, 2002, `{"alerts":{"dwellTime":[],"duplicate":{"same_email":true,"same_name":false,"same_phone":false,"same_linkedin":false,"additional_message":""}}}`)
	serveMergeModal(f, 1002, 2002, 1002, 1009)
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	if !reflect.DeepEqual(rows[0]["person_ids"], []any{float64(1002), float64(1009)}) || !reflect.DeepEqual(rows[0]["matches"], []any{"same_email"}) {
		t.Fatalf("row %v", rows[0])
	}
	if apps := rows[0]["applications"].([]any); len(apps) != 1 {
		t.Fatalf("only the swept person's applications are known: %v", apps)
	}
}

func TestCandidateDuplicatesJobNotFound(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	f.handle("/plans/101/candidates", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	rows, _, err := run(t, f, "", "candidate", "duplicates")
	oErr := wantExit(t, err, output.ExitGeneral, "job_not_found")
	if oErr.Input != "101" {
		t.Fatalf("input %q", oErr.Input)
	}
	if len(rows) != 1 {
		t.Fatalf("an incomplete sweep prints no rows: %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != true || m["error"] != "job_not_found" || m["next_cursor"] != nil {
		t.Fatalf("meta %v", m)
	}
}

func TestCandidateDuplicatesForbiddenJob(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	f.handle("/plans/100/candidates", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	rows, _, err := run(t, f, "", "candidate", "duplicates")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	if m := meta(t, rows); m["error"] != "forbidden" {
		t.Fatalf("meta %v", m)
	}
}

func TestCandidateDuplicatesParseErrorPage(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	f.handle("/plans/101/candidates", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body><p>Something else</p></body></html>`)
	})
	rows, _, err := run(t, f, "", "candidate", "duplicates")
	wantExit(t, err, output.ExitGeneral, "parse_error")
	if m := meta(t, rows); m["error"] != "parse_error" || len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
}

func TestCandidateDuplicatesJobListNotAuthed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/alljobs/list", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/users/sign_in.json", http.StatusFound)
	})
	rows, _, err := run(t, f, "", "candidate", "duplicates")
	wantExit(t, err, output.ExitAuth, "not_authed")
	if m := meta(t, rows); m["error"] != "not_authed" {
		t.Fatalf("meta %v", m)
	}
}

func TestCandidateDuplicatesCrossPersonParseError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *fakeGreenhouse)
	}{
		{"alerts without alerts key", func(f *fakeGreenhouse) {
			serveAlerts(f, 1001, 2001, `{"dwellTime":[]}`)
		}},
		{"merge modal without values", func(f *fakeGreenhouse) {
			serveAlerts(f, 1001, 2001, phoneDuplicate(""))
			f.handle("/people/1001/applications/2001/redesign/merge_modal", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"potentialPrimaryPerson":null,"secondaryPerson":null}`)
			})
		}},
		{"alerts is html", func(f *fakeGreenhouse) {
			f.handle("/people/1001/applications/2001/redesign/alerts", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<html><body>nope</body></html>`)
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			twoJobs(f)
			tc.setup(f)
			rows, _, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
			wantExit(t, err, output.ExitGeneral, "parse_error")
			// The same_person row was already printed; the trailer says the
			// cross-person pass did not finish.
			if len(rows) != 2 || !reflect.DeepEqual(rows[0]["matches"], []any{"same_person"}) {
				t.Fatalf("rows %v", rows)
			}
			if m := meta(t, rows); m["has_more"] != true || m["error"] != "parse_error" {
				t.Fatalf("meta %v", m)
			}
		})
	}
}

func TestCandidateDuplicatesCrossPersonInlineErrors(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	// Alice: a private candidate, every profile endpoint 403s. Bob: no
	// alerts handler, so the fake answers 404. Carol: a real pair.
	f.handle("/people/1001/applications/2001/redesign/alerts", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	serveAlerts(f, 1003, 2003, phoneDuplicate(""))
	serveMergeModal(f, 1003, 2003, 1003, 1002)
	rows, stderr, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
	wantExit(t, err, output.ExitGeneral, "")
	if stderr != "" {
		t.Fatalf("inline errors print nothing on stderr: %q", stderr)
	}
	if len(rows) != 5 {
		t.Fatalf("rows %v", rows)
	}
	if !reflect.DeepEqual(rows[0]["matches"], []any{"same_person"}) {
		t.Fatalf("row 0 %v", rows[0])
	}
	for i, want := range []struct {
		pid  float64
		code string
	}{{1001, "forbidden"}, {1002, "not_found"}} {
		row := rows[1+i]
		if !reflect.DeepEqual(row["person_ids"], []any{want.pid}) || row["error"] != want.code || row["detail"] == nil {
			t.Fatalf("row %d %v", 1+i, row)
		}
		if row["applications"] != nil || row["matches"] != nil {
			t.Fatalf("an error row carries no findings: %v", row)
		}
	}
	if !reflect.DeepEqual(rows[3]["person_ids"], []any{float64(1002), float64(1003)}) {
		t.Fatalf("the pair is still reported from Carol's side: %v", rows[3])
	}
	if m := meta(t, rows); m["has_more"] != false || m["error_count"] != float64(2) || m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
}

func TestCandidateDuplicatesCrossPersonMergeModalForbidden(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	serveAlerts(f, 1001, 2001, noDuplicate)
	serveAlerts(f, 1002, 2002, phoneDuplicate(""))
	f.handle("/people/1002/applications/2002/redesign/merge_modal", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	serveAlerts(f, 1003, 2003, noDuplicate)
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
	wantExit(t, err, output.ExitGeneral, "")
	if len(rows) != 3 || rows[1]["error"] != "forbidden" {
		t.Fatalf("rows %v", rows)
	}
	if m := meta(t, rows); m["error_count"] != float64(1) {
		t.Fatalf("meta %v", m)
	}
}

func TestCandidateDuplicatesCrossPersonRateLimitedFatal(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	// Alice is a private candidate (inline row), then Bob's alerts are rate
	// limited (fatal): the trailer carries both the count and the error.
	f.handle("/people/1001/applications/2001/redesign/alerts", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	f.handle("/people/1002/applications/2002/redesign/alerts", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
	wantExit(t, err, output.ExitRateLimit, "rate_limited")
	if len(rows) != 3 || rows[1]["error"] != "forbidden" {
		t.Fatalf("rows %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != true || m["error"] != "rate_limited" || m["error_count"] != float64(1) {
		t.Fatalf("meta %v", m)
	}
	if f.count("/people/1003/applications/2003/redesign/alerts") != 0 {
		t.Fatal("a fatal error stops the pass")
	}
}

func TestCandidateDuplicatesRowOrder(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPages(f, jobsJSON(100, 2, 2))
	// Sweep order: Carol, Alice, Bob on job 100; Alice, Carol on job 101.
	serveCandidateStatuses(f, "100", map[string][]string{"4000005006": {candidatesHTML([]string{
		candidateRow(1003, 2001, "Carol Chen", "", activeStatus("Offer", "")),
		candidateRow(1001, 2002, "Alice Adams", "", activeStatus("Onsite", "")),
		candidateRow(1002, 2003, "Bob Brown", "", activeStatus("Onsite", "")),
	})}})
	serveCandidateStatuses(f, "101", map[string][]string{"4000005006": {candidatesHTML([]string{
		candidateRow(1001, 2004, "Alice Adams", "", activeStatus("Offer", "")),
		candidateRow(1003, 2005, "Carol Chen", "", activeStatus("Offer", "")),
	})}})
	// Two pairs. Carol (swept first) pairs with 1009, outside the sweep;
	// Alice and Bob pair with each other, surfaced from both sides. Sorted
	// by id the Alice-Bob pair would come first, so the order proves first
	// appearance.
	serveAlerts(f, 1003, 2001, `{"alerts":{"duplicate":{"same_linkedin":true}}}`)
	serveMergeModal(f, 1003, 2001, 1009, 1003)
	serveAlerts(f, 1001, 2002, phoneDuplicate(""))
	serveMergeModal(f, 1001, 2002, 1002, 1001)
	serveAlerts(f, 1002, 2003, phoneDuplicate(""))
	serveMergeModal(f, 1002, 2003, 1002, 1001)
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--cross-person")
	if err != nil {
		t.Fatal(err)
	}
	var got [][]any
	for _, r := range rows[:len(rows)-1] {
		got = append(got, []any{r["person_ids"], r["matches"]})
	}
	want := [][]any{
		{[]any{float64(1003)}, []any{"same_person"}},
		{[]any{float64(1001)}, []any{"same_person"}},
		{[]any{float64(1003), float64(1009)}, []any{"same_linkedin"}},
		{[]any{float64(1001), float64(1002)}, []any{"same_name", "same_phone"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order\n got %v\nwant %v", got, want)
	}
	// The Alice-Bob pair lists every swept application of both, in sweep
	// order.
	var apps []float64
	for _, a := range rows[3]["applications"].([]any) {
		apps = append(apps, a.(map[string]any)["application_id"].(float64))
	}
	if !reflect.DeepEqual(apps, []float64{2002, 2003, 2004}) {
		t.Fatalf("applications %v", apps)
	}
	if f.count("/people/1001/applications/2002/redesign/merge_modal") != 1 || f.count("/people/1002/applications/2003/redesign/merge_modal") != 1 {
		t.Fatal("both sides of a pair are read; only the first is printed")
	}
}

func TestCandidateDuplicatesInvalidJob(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	rows, _, err := run(t, f, "", "candidate", "duplicates", "--job", "100", "--job", "abc")
	wantExit(t, err, output.ExitGeneral, "invalid_job_id")
	if len(rows) != 0 {
		t.Fatalf("no trailer before the first request: %v", rows)
	}
	if len(f.seen()) != 0 {
		t.Fatal("every --job is validated before any request")
	}
}

func TestCandidateDuplicatesFields(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	rows, _, err := run(t, f, "", "--fields", "person_ids,url", "candidate", "duplicates")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 2 || rows[0]["url"] == nil {
		t.Fatalf("row %v", rows[0])
	}
}

func TestCandidateDuplicatesQuiet(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	twoJobs(f)
	rows, _, err := run(t, f, "", "--quiet", "candidate", "duplicates")
	if err != nil || len(rows) != 0 {
		t.Fatalf("rows %v err %v", rows, err)
	}
}
