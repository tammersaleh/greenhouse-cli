package cmd

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// candidateRow renders one synthetic candidate entry in the live shape: a
// table.person carrying the ids, holding a single tr.candidate. status is
// the inner markup of div.status. The submit-feedback-link is rendered on
// every row, as live.
func candidateRow(personID, appID int, name, company, status string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<table class="person" application="%d" person="%d" data-provides="application_row" data-provides-for="%d" current-interview-stage-id="%d" candidate_hiring_plan="4563558006">`, appID, personID, appID, 7000+appID-1000)
	fmt.Fprintf(&b, `<tr class="basic-info clickable candidate"><td class="bulk-action-item-container"><input class="bulk-checkbox" type="checkbox"/></td><td class="person-info-column" href="/people/%d?application_id=%d&amp;src=search"><p class="name pii-blur"><a href="/people/%d?application_id=%d&amp;src=search">%s</a></p>`, personID, appID, personID, appID, name)
	if company != "" {
		fmt.Fprintf(&b, `<p class="title">%s</p>`, company)
	}
	fmt.Fprintf(&b, `</td><td class="job-info-column"><p class="job"></p><div class="status">%s</div>`, status)
	b.WriteString(`<div class="interview-kit-column"><div class="interview-kit-actions"><a modal_path="/people/1/applications/1/submit_feedback_options" class="submit-feedback-link" href="#">Select Interview Kit</a></div></div>`)
	b.WriteString(`</td></tr></table>`)
	return b.String()
}

// activeStatus renders the active-row status cell: the stage, the separator
// in its own span, the status text, all inside a.toggle-interviews.
func activeStatus(stage, statusText string) string {
	if statusText == "" {
		return `<a href="/s" class="toggle-interviews">` + stage + `</a>`
	}
	return `<a href="/s" class="toggle-interviews">` + stage + `<span style="padding-left: 4px; padding-right: 4px;">·</span>` + statusText + `</a>`
}

// rejectedStatus renders the rejected-row status cell: status first, then
// the separator, then the stage.
func rejectedStatus(statusText, stage string) string {
	return `<span class="status-rejected semi-bold">Rejected</span> ` + statusText + `<span style="padding-left: 4px; padding-right: 4px;">·</span>` + stage
}

// candidatesHTML renders a candidate page: the header table, the rows, and
// pagination links to pages.
func candidatesHTML(rows []string, pages ...int) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><body><table><tr class="table-header"><td class="table-header-item table-header-checkbox-column"></td><td class="table-header-item table-header-name-column">Name</td><td class="table-header-item">Job</td></tr></table>`)
	for _, r := range rows {
		b.WriteString(r)
	}
	if len(rows) == 0 {
		b.WriteString(`<div>No candidate or prospect applications found</div>`)
	}
	b.WriteString(`<nav>`)
	for _, p := range pages {
		fmt.Fprintf(&b, `<a aria-label="Page %d" href="?page=%d">%d</a>`, p, p, p)
	}
	b.WriteString(`</nav></body></html>`)
	return b.String()
}

// serveCandidatePages installs /plans/<job>/candidates serving pages[i] for
// page i+1 (page 1 when the parameter is absent) and 404 beyond.
func serveCandidatePages(f *fakeGreenhouse, jobID string, pages ...string) {
	f.handle("/plans/"+jobID+"/candidates", func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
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
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, pages[page-1])
	})
}

var threeCandidates = []string{
	candidateRow(1001, 2001, "Alice Adams", "Example Corp", activeStatus("Application Review", "Awaiting review")),
	candidateRow(1002, 2002, "Bob Brown", "Example Labs", activeStatus("Preliminary Phone Screen", "Interview scheduled")),
	candidateRow(1003, 2003, "Carol Chen", "", activeStatus("Offer", "")),
}

func TestCandidateListQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"defaults", nil, "hiring_plan_id=4563558006&sort=last_activity+desc&stage_status_id=4000005006&type=all"},
		{"rejected", []string{"--status", "rejected"}, "hiring_plan_id=4563558006&sort=last_activity+desc&stage_status_id=4000000006&type=all"},
		{"hired", []string{"--status", "hired"}, "hiring_plan_id=4563558006&sort=last_activity+desc&stage_status_id=4000003006&type=all"},
		{"stage", []string{"--stage", "Hiring Manager Review"}, "hiring_plan_id=4563558006&in_stages=Hiring+Manager+Review&sort=last_activity+desc&stage_status_id=4000005006&type=all"},
		{"cursor", []string{"--cursor", "2"}, "hiring_plan_id=4563558006&page=2&sort=last_activity+desc&stage_status_id=4000005006&type=all"},
		{"combined", []string{"--stage", "Offer", "--status", "hired", "--cursor", "2"}, "hiring_plan_id=4563558006&in_stages=Offer&page=2&sort=last_activity+desc&stage_status_id=4000003006&type=all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			pg := candidatesHTML(threeCandidates)
			serveCandidatePages(f, "4563558006", pg, pg)
			rows, _, err := run(t, f, "", append([]string{"candidate", "list", "--job", "4563558006"}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			last := f.last()
			if last.Path != "/plans/4563558006/candidates" || last.Query.Encode() != tc.want {
				t.Fatalf("request %s?%s\nwant %s", last.Path, last.Query.Encode(), tc.want)
			}
			if last.XHR != "" {
				t.Fatal("candidate table is a page fetch, not an XHR")
			}
			if len(rows) != 4 {
				t.Fatalf("rows: %v", rows)
			}
			if m := meta(t, rows); m["has_more"] != false {
				t.Fatalf("no pagination links means no more pages: %v", m)
			}
		})
	}
}

func TestCandidateListRows(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006", candidatesHTML(threeCandidates))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	// url is built from --api-url (the fake's address), never copied from the row's href.
	want := []map[string]any{
		{"job_id": float64(4563558006), "person_id": float64(1001), "application_id": float64(2001), "interview_stage_id": float64(8001), "name": "Alice Adams", "company": "Example Corp", "stage": "Application Review", "status_text": "Awaiting review", "url": f.srv.URL + "/people/1001?application_id=2001"},
		{"job_id": float64(4563558006), "person_id": float64(1002), "application_id": float64(2002), "interview_stage_id": float64(8002), "name": "Bob Brown", "company": "Example Labs", "stage": "Preliminary Phone Screen", "status_text": "Interview scheduled", "url": f.srv.URL + "/people/1002?application_id=2002"},
		{"job_id": float64(4563558006), "person_id": float64(1003), "application_id": float64(2003), "interview_stage_id": float64(8003), "name": "Carol Chen", "company": "", "stage": "Offer", "status_text": "", "url": f.srv.URL + "/people/1003?application_id=2003"},
	}
	for i, w := range want {
		if fmt.Sprint(rows[i]) != fmt.Sprint(w) {
			t.Errorf("row %d:\n got %v\nwant %v", i, rows[i], w)
		}
	}
}

// Rejected rows lead with the status; stage and status_text must not swap.
func TestCandidateListRejectedRows(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006", candidatesHTML([]string{
		candidateRow(1005, 2005, "Eve Evans", "Example Inc", rejectedStatus("Sep 30, 2026", "Hiring Manager Review")),
	}))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006", "--status", "rejected")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["stage"] != "Hiring Manager Review" || rows[0]["status_text"] != "Rejected Sep 30, 2026" {
		t.Fatalf("rows: %v", rows)
	}
}

func TestCandidateListLimitRejected(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006", candidatesHTML(threeCandidates))
	_, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006", "--limit", "5")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
	if f.count("/plans/4563558006/candidates") != 0 {
		t.Fatal("rejected flags must not reach the network")
	}
}

func TestCandidateListFlagErrors(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	if _, _, err := run(t, f, "", "candidate", "list"); err == nil || !strings.Contains(err.Error(), "--job") {
		t.Fatalf("want kong's missing --job error, got %v", err)
	}
	if _, _, err := run(t, f, "", "candidate", "list", "--job", "1", "--status", "bogus"); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("want kong's enum error, got %v", err)
	}
	_, _, err := run(t, f, "", "candidate", "list", "--job", "abc")
	wantExit(t, err, output.ExitGeneral, "invalid_job_id")
	_, _, err = run(t, f, "", "candidate", "list", "--job", "1", "--cursor", "0")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
	if len(f.requests) != 0 {
		t.Fatal("rejected flags must not reach the network")
	}
}

func TestCandidateListHasMoreFromLinks(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	// Page 1 links to 1..3; a single row proves row count is not consulted.
	serveCandidatePages(f, "4563558006",
		candidatesHTML(threeCandidates[:1], 1, 2, 3),
		candidatesHTML(threeCandidates[1:2], 1, 2, 3),
		candidatesHTML(threeCandidates[2:], 1, 2, 3))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if m := meta(t, rows); m["has_more"] != true || m["next_cursor"] != "2" {
		t.Fatalf("meta: %v", m)
	}
	if f.count("/plans/4563558006/candidates") != 1 {
		t.Fatal("one page per call without --all")
	}

	rows, _, err = run(t, f, "", "candidate", "list", "--job", "4563558006", "--cursor", "3")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["application_id"] != float64(2003) {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != false || m["next_cursor"] != nil {
		t.Fatalf("last page: %v", m)
	}
}

func TestCandidateListAllWalksLinks(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006",
		candidatesHTML(threeCandidates[:1], 1, 2, 3),
		candidatesHTML(threeCandidates[1:2], 1, 2, 3),
		candidatesHTML(threeCandidates[2:], 1, 2, 3),
		candidatesHTML(threeCandidates, 1, 2, 3, 4))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0]["application_id"] != float64(2001) || rows[2]["application_id"] != float64(2003) {
		t.Fatalf("rows: %v", rows)
	}
	if m := meta(t, rows); m["has_more"] != false {
		t.Fatalf("meta: %v", m)
	}
	// Page 3 links only to 1..3, so page 4 is never requested even though it exists.
	if f.count("/plans/4563558006/candidates") != 3 {
		t.Fatalf("requests: %d", f.count("/plans/4563558006/candidates"))
	}
}

func TestCandidateListEmptyTable(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006", candidatesHTML(nil))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006", "--stage", "Offer")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || meta(t, rows)["has_more"] != false {
		t.Fatalf("rows: %v", rows)
	}
}

func TestCandidateListParseError(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006", `<html><body><h1>Candidates</h1><p>No table here</p></body></html>`)
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006")
	wantExit(t, err, output.ExitGeneral, "parse_error")
	if m := meta(t, rows); m["error"] != "parse_error" || m["has_more"] != true {
		t.Fatalf("trailer must flag the incomplete result: %v", m)
	}
}

func TestCandidateListNotAuthed(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "dead-session")
	serveCandidatePages(f, "4563558006", candidatesHTML(threeCandidates))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006")
	wantExit(t, err, output.ExitAuth, "not_authed")
	if m := meta(t, rows); m["error"] != "not_authed" {
		t.Fatalf("meta: %v", m)
	}
}

func TestCandidateListJobNotFound(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	rows, errOut, err := run(t, f, "", "candidate", "list", "--job", "1")
	oErr := wantExit(t, err, output.ExitGeneral, "job_not_found")
	if oErr.Input != "1" || errOut != "" {
		t.Fatalf("err %+v stderr %q", oErr, errOut)
	}
	if m := meta(t, rows); m["error"] != "job_not_found" {
		t.Fatalf("meta: %v", m)
	}
}

func TestCandidateListForbidden(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/plans/4563558006/candidates", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	if m := meta(t, rows); m["error"] != "forbidden" {
		t.Fatalf("meta: %v", m)
	}
}

func TestCandidateListErrorMidWalk(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	// Page 2 has lost its row class: the cells are there, the rows are not.
	broken := strings.ReplaceAll(candidatesHTML(threeCandidates[1:2], 1, 2), `class="basic-info clickable candidate"`, `class="basic-info clickable"`)
	serveCandidatePages(f, "4563558006", candidatesHTML(threeCandidates[:1], 1, 2), broken)
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006", "--all")
	wantExit(t, err, output.ExitGeneral, "parse_error")
	if len(rows) != 2 || rows[0]["application_id"] != float64(2001) {
		t.Fatalf("page 1 rows must precede the trailer: %v", rows)
	}
	if m := meta(t, rows); m["error"] != "parse_error" || m["next_cursor"] != "2" || m["has_more"] != true {
		t.Fatalf("meta: %v", m)
	}
}

func TestCandidateListFullPageNoLinks(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	var many []string
	for i := 0; i < 30; i++ {
		many = append(many, candidateRow(1000+i, 2000+i, "Alice Adams", "Example Corp", activeStatus("Offer", "Pending")))
	}
	serveCandidatePages(f, "4563558006", candidatesHTML(many))
	rows, _, err := run(t, f, "", "candidate", "list", "--job", "4563558006", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 31 || meta(t, rows)["has_more"] != false {
		t.Fatalf("a full page without links is the last page: %d rows, %v", len(rows), meta(t, rows))
	}
}

func TestCandidateListFields(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveCandidatePages(f, "4563558006", candidatesHTML(threeCandidates))
	rows, _, err := run(t, f, "", "--fields", "name,stage", "candidate", "list", "--job", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 2 || rows[0]["name"] != "Alice Adams" || rows[0]["stage"] != "Application Review" {
		t.Fatalf("row: %v", rows[0])
	}
}
