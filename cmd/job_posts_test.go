package cmd

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// jobPostRowHTML renders one tr.job-application in the live 2026-11-04
// shape. classes is the row class list after job-application; tracking
// adds the a.js-tracking-link-icon naming modalPost.
func jobPostRowHTML(postID int64, classes, title, offices, published string, primary bool, boardID int64, board string, modalPost int64) string {
	checked := ""
	if primary {
		checked = ` checked="checked"`
	}
	icon := ""
	if modalPost != 0 {
		icon = fmt.Sprintf(`<a class="js-tracking-link-icon" modal_path="/sourcing/tracking_links/new?greenhouse_job_application_id=%d" href="#"></a>`, modalPost)
	}
	officesHTML := ""
	if offices != "" {
		officesHTML = `<span class="job-application__offices">(` + offices + `)</span>`
	}
	boardHTML := ""
	if boardID != 0 {
		boardHTML = fmt.Sprintf(`<a href="/jobboard/%d">%s</a>`, boardID, board)
	}
	return fmt.Sprintf(`<tr class="job-application %s">
<td class="name-column"><span class="job-application-title">%s</span>%s%s</td>
<td class="primary-column"><input type="radio" name="primary_post" value="%d"%s></td>
<td class="live-column"><div data-react-class="JobApplicationToggle" data-react-props="{&quot;id&quot;:%d}"></div></td>
<td class="linkedin-column"></td>
<td class="first-published-column">%s</td>
<td class="board-column">%s</td>
<td class="applications-column">3</td>
</tr>`, classes, title, officesHTML, icon, postID, checked, postID, published, boardHTML)
}

func jobPostsPageHTML(rows ...string) string {
	return `<!DOCTYPE html><html><body><table id="job_applications"><thead><tr><th>Post</th></tr></thead><tbody>` +
		strings.Join(rows, "\n") + `</tbody></table></body></html>`
}

// serveJobPosts installs /plans/<job>/jobapp serving page for a live
// session and the sign-in redirect otherwise.
func serveJobPosts(f *fakeGreenhouse, jobID, page string) {
	f.handle("/plans/"+jobID+"/jobapp", func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			signInResp()(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	})
}

func TestJobPosts(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPosts(f, "4563558006", jobPostsPageHTML(
		jobPostRowHTML(4712768006, "live external", "Example Engineer", "Petaluma, CA / Remote, US", "09/14/2026", true, 4002165006, "Example Corp", 4712768006),
		jobPostRowHTML(4712769006, "live internal", `Example Engineer <span class="job-tag">Internal</span>`, "", "", false, 4002166006, "Example Corp Internal", 0),
	))
	rows, _, err := run(t, f, "", "job", "posts", "4563558006")
	if err != nil {
		t.Fatal(err)
	}
	last := f.last()
	if last.Path != "/plans/4563558006/jobapp" || last.XHR != "" || !strings.HasPrefix(last.Accept, "text/html") {
		t.Fatalf("jobapp is a plain page request: %+v", last)
	}
	if len(rows) != 3 {
		t.Fatalf("rows: %v", rows)
	}
	want := []map[string]any{
		{"input": "4563558006", "job_id": float64(4563558006), "job_post_id": float64(4712768006), "title": "Example Engineer", "internal": false, "live": true, "primary": true,
			"tracking_links_supported": true, "location": "Petaluma, CA / Remote, US", "first_published_at": "09/14/2026", "first_published_at_iso": "2026-09-14",
			"job_board_id": float64(4002165006), "job_board": "Example Corp", "url": f.srv.URL + "/plans/4563558006/jobapp"},
		{"input": "4563558006", "job_id": float64(4563558006), "job_post_id": float64(4712769006), "title": "Example Engineer", "internal": true, "live": true, "primary": false,
			"tracking_links_supported": false, "location": "", "first_published_at": nil,
			"job_board_id": float64(4002166006), "job_board": "Example Corp Internal", "url": f.srv.URL + "/plans/4563558006/jobapp"},
	}
	for i, w := range want {
		if fmt.Sprint(rows[i]) != fmt.Sprint(w) {
			t.Errorf("row %d:\n got %v\nwant %v", i, rows[i], w)
		}
	}
	if v, ok := rows[1]["first_published_at"]; !ok || v != nil {
		t.Fatalf("empty first-published cell is null: %v", rows[1])
	}
	if _, ok := rows[1]["first_published_at_iso"]; ok {
		t.Fatalf("no _iso without a date: %v", rows[1])
	}
	m := meta(t, rows)
	if m["has_more"] != false || m["error_count"] != nil {
		t.Fatalf("meta: %v", m)
	}
}

func TestJobPostsErrorsInline(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveJobPosts(f, "4563558006", jobPostsPageHTML(
		jobPostRowHTML(4712768006, "live external", "Example Engineer", "", "09/14/2026", true, 4002165006, "Example Corp", 4712768006),
	))
	serveJobPosts(f, "4563559006", `<html><body><p>Job Setup</p></body></html>`)
	f.handle("/plans/4563560006/jobapp", statusResp(http.StatusForbidden))
	rows, _, err := run(t, f, "", "job", "posts", "abc", "4563558006", "4563559006", "4563560006", "1")
	wantExit(t, err, output.ExitGeneral, "")
	if len(rows) != 6 {
		t.Fatalf("rows: %v", rows)
	}
	if rows[0]["error"] != "invalid_job_id" || rows[0]["input"] != "abc" {
		t.Fatalf("row 0: %v", rows[0])
	}
	if rows[1]["job_post_id"] != float64(4712768006) {
		t.Fatalf("row 1: %v", rows[1])
	}
	if rows[2]["error"] != "parse_error" || rows[2]["input"] != "4563559006" {
		t.Fatalf("row 2: %v", rows[2])
	}
	if rows[3]["error"] != "forbidden" || rows[3]["input"] != "4563560006" {
		t.Fatalf("row 3: %v", rows[3])
	}
	if rows[4]["error"] != "job_not_found" || rows[4]["input"] != "1" || !strings.Contains(fmt.Sprint(rows[4]["hint"]), "job list") {
		t.Fatalf("row 4: %v", rows[4])
	}
	m := meta(t, rows)
	if m["error_count"] != float64(4) {
		t.Fatalf("meta: %v", m)
	}
}

func TestJobPostsDeadSession(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "dead-session")
	serveJobPosts(f, "4563558006", jobPostsPageHTML())
	rows, _, err := run(t, f, "", "job", "posts", "4563558006")
	wantExit(t, err, output.ExitAuth, "not_authed")
	if m := meta(t, rows); m["error"] != "not_authed" {
		t.Fatalf("meta: %v", m)
	}
}
