package cmd

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

const (
	trackingModalPath  = "/sourcing/tracking_links/new"
	trackingCreatePath = "/sourcing/tracking_links"
)

// trackingModalHTML renders the "Get a Tracking Link" fragment for postID
// in the live 2026-11-04 shape: the form with its hidden post id, the
// select2 user_id, and the source select with a placeholder and optgroups.
func trackingModalHTML(postID int64) string {
	return fmt.Sprintf(`<div class="modal-body">
<form id="create_tracking_link_form" action="/sourcing/tracking_links" method="post">
<input name="utf8" type="hidden" value="&#x2713;">
<input type="hidden" name="authenticity_token" value="synthetic-form-token">
<input type="hidden" name="greenhouse_job_application_id" value="%d">
<input type="hidden" name="user_id" id="user_id" class="select2" data-url="/people/user_options.json?type=mapped_url">
<select name="source_id" id="tracking_link_source_id">
<option value="">Select a source</option>
<optgroup label="Social Media"><option value="4000008006">LinkedIn (Social Media)</option><option value="4000009006">Twitter</option></optgroup>
<optgroup label="Job Boards"><option value="4000010006">LinkedIn (Social Media)</option><option value="4000011006">Example &amp; Partners</option></optgroup>
</select>
<input type="submit" value="Create">
</form></div>`, postID)
}

// serveTrackingModal installs GET /sourcing/tracking_links/new answering
// the modal for the given posts and the live 500 error page for any other
// id, with the sign-in redirect for a dead session.
func serveTrackingModal(f *fakeGreenhouse, posts ...int64) {
	f.handle(trackingModalPath, func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			signInResp()(w, r)
			return
		}
		asked := r.URL.Query().Get("greenhouse_job_application_id")
		for _, p := range posts {
			if asked == fmt.Sprint(p) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, trackingModalHTML(p))
				return
			}
		}
		// Live 2026-11-04: an unknown post answers the generic HTML error
		// page with status 500, not a 404.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "<html><body><h1>We're sorry, but something went wrong.</h1></body></html>")
	})
}

func TestTrackingLinkSources(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingModal(f, 4712768006)
	rows, _, err := run(t, f, "", "tracking-link", "sources", "4712768006")
	if err != nil {
		t.Fatal(err)
	}
	last := f.last()
	if last.Path != trackingModalPath || last.Query.Get("greenhouse_job_application_id") != "4712768006" || last.XHR != "XMLHttpRequest" || !strings.HasPrefix(last.Accept, "application/json") {
		t.Fatalf("modal is an XHR request: %+v", last)
	}
	if len(rows) != 5 {
		t.Fatalf("rows: %v", rows)
	}
	want := []map[string]any{
		{"input": "4712768006", "job_post_id": float64(4712768006), "source_id": float64(4000008006), "name": "LinkedIn (Social Media)", "group": "Social Media"},
		{"input": "4712768006", "job_post_id": float64(4712768006), "source_id": float64(4000009006), "name": "Twitter", "group": "Social Media"},
		{"input": "4712768006", "job_post_id": float64(4712768006), "source_id": float64(4000010006), "name": "LinkedIn (Social Media)", "group": "Job Boards"},
		{"input": "4712768006", "job_post_id": float64(4712768006), "source_id": float64(4000011006), "name": "Example & Partners", "group": "Job Boards"},
	}
	for i, w := range want {
		if fmt.Sprint(rows[i]) != fmt.Sprint(w) {
			t.Errorf("row %d:\n got %v\nwant %v", i, rows[i], w)
		}
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta: %v", m)
	}
}

func TestTrackingLinkSourcesArguments(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingModal(f, 4712768006)
	_, _, err := run(t, f, "", "tracking-link", "sources")
	if err == nil || !strings.Contains(err.Error(), "<post>") {
		t.Fatalf("missing positional: %v", err)
	}
	_, _, err = run(t, f, "", "tracking-link", "sources", "4712768006", "4712769006")
	if err == nil || !strings.Contains(err.Error(), "unexpected argument") {
		t.Fatalf("two positionals: %v", err)
	}
	for _, bad := range []string{"abc", "0", "1.5", ""} {
		rows, _, err := run(t, f, "", "tracking-link", "sources", bad)
		oErr := wantExit(t, err, output.ExitGeneral, "invalid_job_post_id")
		if !strings.Contains(oErr.Hint, "greenhouse job posts") || len(rows) != 0 {
			t.Fatalf("%q: err %+v rows %v", bad, oErr, rows)
		}
	}
	if len(f.seen()) != 0 {
		t.Fatalf("nothing may reach the network: %v", methodsOf(f.seen()))
	}
}

func TestTrackingLinkSourcesErrors(t *testing.T) {
	tests := []struct {
		name     string
		post     string
		session  string
		modal    http.HandlerFunc
		wantCode int
		wantErr  string
	}{
		{"unknown post (live: 500 error page)", "4712769006", "live-session", nil, output.ExitGeneral, "job_post_not_found"},
		{"404 is mapped the same way", "4712768006", "live-session", statusResp(http.StatusNotFound), output.ExitGeneral, "job_post_not_found"},
		{"dead session", "4712768006", "dead-session", nil, output.ExitAuth, "not_authed"},
		{"403", "4712768006", "live-session", statusResp(http.StatusForbidden), output.ExitGeneral, "forbidden"},
		{"form for another post", "4712768006", "live-session", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, trackingModalHTML(4712769006))
		}, output.ExitGeneral, "parse_error"},
		{"hiring_plan_id variant", "4712768006", "live-session", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `<form id="create_tracking_link_form"><select name="greenhouse_job_application_id"><option value="4712768006">Post</option></select><select id="tracking_link_source_id"><option value="1">A</option></select></form>`)
		}, output.ExitGeneral, "parse_error"},
		{"json instead of the fragment", "4712768006", "live-session", jsonResp(200, `{"status":"error"}`), output.ExitGeneral, "parse_error"},
		{"503 after retries", "4712768006", "live-session", statusResp(http.StatusServiceUnavailable), output.ExitGeneral, "http_error"},
		{"other 5xx stays http_error", "4712768006", "live-session", statusResp(http.StatusNotImplemented), output.ExitGeneral, "http_error"},
		{"other 4xx stays http_error", "4712768006", "live-session", statusResp(http.StatusUnprocessableEntity), output.ExitGeneral, "http_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, tt.session)
			serveTrackingModal(f, 4712768006)
			if tt.modal != nil {
				f.handle(trackingModalPath, tt.modal)
			}
			rows, _, err := run(t, f, "", "tracking-link", "sources", tt.post)
			oErr := wantExit(t, err, tt.wantCode, tt.wantErr)
			if tt.wantErr == "job_post_not_found" && (oErr.Input != tt.post || oErr.Endpoint != trackingModalPath || !strings.Contains(oErr.Hint, "greenhouse job posts")) {
				t.Fatalf("err %+v", oErr)
			}
			if tt.wantErr == "job_post_not_found" && f.count(trackingModalPath) != 1 {
				t.Fatalf("a 500 is the not-found answer, never retried: %d requests", f.count(trackingModalPath))
			}
			if m := meta(t, rows); m["error"] != tt.wantErr || len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
		})
	}
}
