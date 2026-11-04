package cmd

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// trackingCreated is the live 2026-11-04 create response for token.
func trackingCreated(token string) http.HandlerFunc {
	return jsonResp(200, `{"status":"success","url":"https://grnh.se/`+token+`"}`)
}

// serveTrackingCreate installs the modal for post 4712768006 and the create
// POST answering posts in order (the last repeats). Any other method on the
// create path fails loudly.
func serveTrackingCreate(f *fakeGreenhouse, posts ...http.HandlerFunc) {
	serveTrackingModal(f, 4712768006)
	post := &scripted{responses: posts}
	f.handle(trackingCreatePath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		post.ServeHTTP(w, r)
	})
}

func TestTrackingLinkCreateValidatedBeforeNetwork(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingCreate(f, trackingCreated("8aenu4kc6us"))

	_, _, err := run(t, f, "", "tracking-link", "create", "4712768006")
	if err == nil || !strings.Contains(err.Error(), "--source") {
		t.Fatalf("missing --source: %v", err)
	}
	_, _, err = run(t, f, "", "tracking-link", "create", "4712768006", "4712769006", "--source", "4000008006")
	if err == nil || !strings.Contains(err.Error(), "unexpected argument") {
		t.Fatalf("two positionals: %v", err)
	}
	for _, tt := range []struct {
		args []string
		code string
		hint string
	}{
		{[]string{"4712768006", "--source", "abc"}, "invalid_flags", "tracking-link sources"},
		{[]string{"4712768006", "--source", "0"}, "invalid_flags", "tracking-link sources"},
		{[]string{"4712768006", "--source", "4000008006", "--credit", "alice"}, "invalid_flags", "--credit me"},
		{[]string{"4712768006", "--source", "4000008006", "--credit", "0"}, "invalid_flags", "--credit me"},
		{[]string{"4712768006", "--source", "4000008006", "--credit", "ME"}, "invalid_flags", "--credit me"},
		{[]string{"abc", "--source", "4000008006"}, "invalid_job_post_id", "job posts"},
	} {
		rows, _, err := run(t, f, "", append([]string{"tracking-link", "create"}, tt.args...)...)
		oErr := wantExit(t, err, output.ExitGeneral, tt.code)
		if !strings.Contains(oErr.Hint, tt.hint) || len(rows) != 0 {
			t.Fatalf("%v: err %+v rows %v", tt.args, oErr, rows)
		}
	}
	if len(f.seen()) != 0 {
		t.Fatalf("nothing may reach the network: %v", methodsOf(f.seen()))
	}
}

func TestTrackingLinkCreateHappyPath(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingCreate(f, trackingCreated("8aenu4kc6us"))

	rows, stderr, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006")
	if err != nil {
		t.Fatalf("%v stderr=%s", err, stderr)
	}
	want := []string{"GET " + trackingModalPath, "GET /dashboard", "POST " + trackingCreatePath}
	if got := methodsOf(f.seen()); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("request order %v, want %v", got, want)
	}
	post := f.seen()[2]
	for name, got := range map[string][2]string{
		"Content-Type":     {post.ContentType, "application/x-www-form-urlencoded"},
		"Accept":           {post.Accept, "application/json, text/javascript, */*; q=0.01"},
		"X-Requested-With": {post.XHR, "XMLHttpRequest"},
		"X-CSRF-Token":     {post.CSRFToken, testCSRFToken},
		"Cookie":           {post.Cookie, "_session_id=live-session"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s = %q, want %q", name, got[0], got[1])
		}
	}
	if len(post.Form) != 3 || post.Form.Get("greenhouse_job_application_id") != "4712768006" || post.Form.Get("source_id") != "4000008006" {
		t.Fatalf("form %v", post.Form)
	}
	if v, ok := post.Form["user_id"]; !ok || len(v) != 1 || v[0] != "" {
		t.Fatalf("user_id is sent empty for nobody: %v", post.Form)
	}
	if len(rows) != 2 {
		t.Fatalf("want one row and a trailer: %v", rows)
	}
	wantRow := map[string]any{
		"input": "4712768006", "job_post_id": float64(4712768006), "source_id": float64(4000008006), "source": "LinkedIn (Social Media)",
		"credited_user_id": nil, "token": "8aenu4kc6us", "url": "https://grnh.se/8aenu4kc6us",
	}
	if fmt.Sprint(rows[0]) != fmt.Sprint(wantRow) {
		t.Fatalf("row\n got %v\nwant %v", rows[0], wantRow)
	}
	if v, ok := rows[0]["credited_user_id"]; !ok || v != nil {
		t.Fatalf("credited_user_id is an explicit null: %v", rows[0])
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
}

func TestTrackingLinkCreateCredit(t *testing.T) {
	// Source 4000011006 has a unique, entity-escaped name, so the row's
	// source proves the option was matched by id and decoded once.
	tests := []struct {
		name   string
		credit string
		userID string
		row    float64
	}{
		{"numeric id", "123", "123", 123},
		{"me", "me", fmt.Sprint(testUserID), float64(testUserID)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveTrackingCreate(f, trackingCreated("9ioi4o5z6us"))
			rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000011006", "--credit", tt.credit)
			if err != nil {
				t.Fatal(err)
			}
			post := postsIn(f.seen())[0]
			if post.Form.Get("user_id") != tt.userID || post.Form.Get("source_id") != "4000011006" || len(post.Form) != 3 {
				t.Fatalf("form %v", post.Form)
			}
			if rows[0]["credited_user_id"] != tt.row || rows[0]["source"] != "Example & Partners" || rows[0]["source_id"] != float64(4000011006) || rows[0]["token"] != "9ioi4o5z6us" {
				t.Fatalf("row %v", rows[0])
			}
			// me is resolved from the stored credentials, never the network.
			if f.count("/dashboard") != 1 {
				t.Fatalf("dashboard fetched %d times, want once for the CSRF token", f.count("/dashboard"))
			}
		})
	}
}

func TestTrackingLinkCreateIdentityUnavailable(t *testing.T) {
	isolate(t)
	f := newFakeGreenhouse(t)
	t.Setenv("GREENHOUSE_COOKIE", "_session_id=live-session")
	serveTrackingCreate(f, trackingCreated("9ioi4o5z6us"))
	rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006", "--credit", "me")
	oErr := wantExit(t, err, output.ExitGeneral, "identity_unavailable")
	if oErr.Input != "4712768006" || !strings.Contains(oErr.Hint, "--credit <user_id>") || !strings.Contains(oErr.Hint, "auth login --chrome") {
		t.Fatalf("err %+v", oErr)
	}
	if len(rows) != 0 || len(f.seen()) != 0 {
		t.Fatalf("no trailer and no request: rows %v requests %v", rows, methodsOf(f.seen()))
	}
	// The same env session mints fine without --credit me.
	rows, _, err = run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006", "--credit", "123")
	if err != nil || rows[0]["credited_user_id"] != float64(123) {
		t.Fatalf("err %v rows %v", err, rows)
	}
}

func TestTrackingLinkCreateSourceNotFound(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingCreate(f, trackingCreated("8aenu4kc6us"))
	rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000099006")
	oErr := wantExit(t, err, output.ExitGeneral, "source_not_found")
	if oErr.Input != "4712768006" || !strings.Contains(oErr.Hint, "greenhouse tracking-link sources 4712768006") || !strings.Contains(oErr.Detail, "4000099006") {
		t.Fatalf("err %+v", oErr)
	}
	if m := meta(t, rows); m["error"] != "source_not_found" || len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
	if got := methodsOf(f.seen()); fmt.Sprint(got) != fmt.Sprint([]string{"GET " + trackingModalPath}) {
		t.Fatalf("no CSRF fetch and no POST after a failed preflight: %v", got)
	}
}

func TestTrackingLinkCreatePreflightErrors(t *testing.T) {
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
		{"503 budget exhausted stays http_error", "4712768006", "live-session", statusResp(http.StatusServiceUnavailable), output.ExitGeneral, "http_error"},
		{"other 5xx stays http_error", "4712768006", "live-session", statusResp(http.StatusNotImplemented), output.ExitGeneral, "http_error"},
		{"dead session", "4712768006", "dead-session", nil, output.ExitAuth, "not_authed"},
		{"403", "4712768006", "live-session", statusResp(http.StatusForbidden), output.ExitGeneral, "forbidden"},
		{"form for another post", "4712768006", "live-session", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, trackingModalHTML(4712769006))
		}, output.ExitGeneral, "parse_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, tt.session)
			serveTrackingCreate(f, trackingCreated("8aenu4kc6us"))
			if tt.modal != nil {
				f.handle(trackingModalPath, tt.modal)
			}
			rows, _, err := run(t, f, "", "tracking-link", "create", tt.post, "--source", "4000008006")
			wantExit(t, err, tt.wantCode, tt.wantErr)
			if m := meta(t, rows); m["error"] != tt.wantErr || len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
			if len(postsIn(f.seen())) != 0 || f.count("/dashboard") != 0 {
				t.Fatalf("a failed preflight must not POST: %v", methodsOf(f.seen()))
			}
			if tt.wantErr == "job_post_not_found" && f.count(trackingModalPath) != 1 {
				t.Fatalf("a 500 is the not-found answer, never retried: %d requests", f.count(trackingModalPath))
			}
		})
	}
}

func TestTrackingLinkCreatePostRejected(t *testing.T) {
	tests := []struct {
		name     string
		post     http.HandlerFunc
		wantCode int
		wantErr  string
		detail   string
	}{
		{"404 after the preflight is http_error", jsonResp(http.StatusNotFound, `{"status":"error"}`), output.ExitGeneral, "http_error", "HTTP 404 from " + trackingCreatePath},
		{"422 json error", jsonResp(http.StatusUnprocessableEntity, `{"error":"Source can't be blank"}`), output.ExitGeneral, "http_error", "HTTP 422 from " + trackingCreatePath + ": Source can't be blank"},
		{"401", statusResp(http.StatusUnauthorized), output.ExitAuth, "not_authed", ""},
		{"sign-in redirect", signInResp(), output.ExitAuth, "not_authed", ""},
		{"403", statusResp(http.StatusForbidden), output.ExitGeneral, "forbidden", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveTrackingCreate(f, tt.post)
			rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006")
			oErr := wantExit(t, err, tt.wantCode, tt.wantErr)
			if tt.detail != "" && !strings.HasPrefix(oErr.Detail, tt.detail) {
				t.Fatalf("detail %q, want prefix %q", oErr.Detail, tt.detail)
			}
			if oErr.Err == "job_post_not_found" || strings.Contains(oErr.Hint, "tracking-link create") {
				t.Fatalf("a definitive rejection is neither not-found nor unknown: %+v", oErr)
			}
			if m := meta(t, rows); m["error"] != tt.wantErr || len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
			if n := len(postsIn(f.seen())); n != 1 {
				t.Fatalf("a definitive rejection is never retried: %d POSTs", n)
			}
		})
	}
}

func TestTrackingLinkCreateWriteOutcomeUnknown(t *testing.T) {
	const rerun = "greenhouse tracking-link create 4712768006 --source 4000008006 --credit 123"
	const serverURL = "evil.example.com/8aenu4kc6us"
	tests := []struct {
		name  string
		post  http.HandlerFunc
		posts int
	}{
		{"2xx html body", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html><body>ok</body></html>")
		}, 1},
		{"status error on 200", jsonResp(200, `{"status":"error"}`), 1},
		{"success without url", jsonResp(200, `{"status":"success"}`), 1},
		{"url on another host", jsonResp(200, `{"status":"success","url":"https://`+serverURL+`"}`), 1},
		{"url with a query", jsonResp(200, `{"status":"success","url":"https://grnh.se/8aenu4kc6us?x=1"}`), 1},
		{"url with two segments", jsonResp(200, `{"status":"success","url":"https://grnh.se/a/b"}`), 1},
		{"302 to another page", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/sourcing/stats", http.StatusFound) }, 1},
		{"500", statusResp(http.StatusInternalServerError), 1},
		{"connection dropped", dropConnection, 1},
		{"503 budget exhausted", statusResp(http.StatusServiceUnavailable), 3},
		{"429 budget exhausted", statusResp(http.StatusTooManyRequests), 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveTrackingCreate(f, tt.post)
			rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006", "--credit", "123")
			oErr := wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
			if oErr.Input != "4712768006" || oErr.Endpoint != trackingCreatePath || !strings.Contains(oErr.Hint, rerun) {
				t.Fatalf("err %+v", oErr)
			}
			// A URL the server sent that failed validation never reaches output.
			if strings.Contains(oErr.Detail, serverURL) || strings.Contains(oErr.Detail, "grnh.se/8aenu4kc6us") || strings.Contains(oErr.Detail, "grnh.se/a/b") {
				t.Fatalf("detail repeats the rejected url: %+v", oErr)
			}
			if m := meta(t, rows); m["error"] != "write_outcome_unknown" || len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
			if n := len(postsIn(f.seen())); n != tt.posts {
				t.Fatalf("%d POSTs, want %d", n, tt.posts)
			}
			if f.count(trackingModalPath) != 1 {
				t.Fatalf("the preflight runs once; retries carry no check: %d", f.count(trackingModalPath))
			}
		})
	}
}

func TestTrackingLinkCreateRerunHintIsCanonical(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingCreate(f, statusResp(http.StatusInternalServerError))
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{" 4712768006 ", "--source", "+4000008006", "--credit", "0123"}, "greenhouse tracking-link create 4712768006 --source 4000008006 --credit 123"},
		{[]string{"4712768006", "--source", "4000008006", "--credit", "me"}, "greenhouse tracking-link create 4712768006 --source 4000008006 --credit me"},
		{[]string{"4712768006", "--source", "4000008006"}, "greenhouse tracking-link create 4712768006 --source 4000008006"},
	} {
		_, _, err := run(t, f, "", append([]string{"tracking-link", "create"}, tt.args...)...)
		oErr := wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
		if !strings.Contains(oErr.Hint, "'"+tt.want+"'") {
			t.Fatalf("%v: hint %q should name %q", tt.args, oErr.Hint, tt.want)
		}
	}
}

func TestTrackingLinkCreateRetryReturnsSameToken(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingCreate(f, statusResp(http.StatusServiceUnavailable), trackingCreated("8aenu4kc6us"))
	rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006")
	if err != nil {
		t.Fatal(err)
	}
	posts := postsIn(f.seen())
	if len(posts) != 2 {
		t.Fatalf("%d POSTs, want 503 then 200", len(posts))
	}
	if fmt.Sprint(posts[0].Form) != fmt.Sprint(posts[1].Form) {
		t.Fatalf("the retry must replay the same form: %v vs %v", posts[0].Form, posts[1].Form)
	}
	if rows[0]["token"] != "8aenu4kc6us" || rows[0]["url"] != "https://grnh.se/8aenu4kc6us" {
		t.Fatalf("row %v", rows[0])
	}
	if m := meta(t, rows); m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
}

func TestTrackingLinkCreateCSRFFetchFailureKeepsItsCode(t *testing.T) {
	tests := []struct {
		name      string
		dashboard http.HandlerFunc
		wantCode  int
		wantErr   string
	}{
		{"503 after retries", statusResp(http.StatusServiceUnavailable), output.ExitGeneral, "http_error"},
		{"connection dropped", dropConnection, output.ExitNetwork, "network_error"},
		{"no csrf meta", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><script class="js-metadata" data-key="Greenhouse.userId" data-value="1"></script></head></html>`)
		}, output.ExitGeneral, "parse_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveTrackingCreate(f, trackingCreated("8aenu4kc6us"))
			f.handle("/dashboard", tt.dashboard)
			rows, _, err := run(t, f, "", "tracking-link", "create", "4712768006", "--source", "4000008006")
			oErr := wantExit(t, err, tt.wantCode, tt.wantErr)
			if oErr.Err == "write_outcome_unknown" || strings.Contains(oErr.Hint, "tracking-link create") {
				t.Fatalf("nothing was sent, so the outcome is known: %+v", oErr)
			}
			if len(postsIn(f.seen())) != 0 {
				t.Fatal("no POST without a token")
			}
			if m := meta(t, rows); m["error"] != tt.wantErr {
				t.Fatalf("meta %v", m)
			}
		})
	}
}

func TestTrackingLinkCreateTraceRedaction(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveTrackingCreate(f, statusResp(http.StatusServiceUnavailable), trackingCreated("8aenu4kc6us"))
	_, stderr, err := run(t, f, "", "--trace", "tracking-link", "create", "4712768006", "--source", "4000008006", "--credit", "123")
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{testCSRFToken, "live-session", "_session_id", "source_id", "user_id", "4000008006", "8aenu4kc6us", "grnh.se"} {
		if strings.Contains(stderr, leak) {
			t.Fatalf("trace leaks %q:\n%s", leak, stderr)
		}
	}
	posts := 0
	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		if strings.Contains(line, `"method":"POST"`) {
			posts++
			if !strings.Contains(line, `"path":"`+trackingCreatePath+`"`) {
				t.Errorf("post event %s", line)
			}
		}
	}
	if posts != 2 {
		t.Fatalf("want two POST events (503 then 200), got %d:\n%s", posts, stderr)
	}
}
