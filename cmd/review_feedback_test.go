package cmd

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

const (
	feedbackPreflightPath = "/applications/review/app_review/2001"
	feedbackSubmitPath    = "/applications/review/app_review/2001/submit_scorecard_feedback"
)

// preflightJSON renders the app_review/<app> response with the given
// current_scorecard JSON (null for none).
func preflightJSON(currentScorecard string) string {
	return `{"app":{"id":2001,"person_id":1001,"applied_date":"2026-09-14","submit_scorecard_feedback_path":"` + feedbackSubmitPath + `","current_scorecard":` + currentScorecard + `,"scorecards_and_feedbacks":[]},"skip":false,"pending":false}`
}

// scorecardJSON is one quick-feedback scorecard as the live server renders
// it (preflight current_scorecard and the POST response, verified
// 2026-10-14): the notes as submitted in raw_body, wrapped in markup in body.
func scorecardJSON(id int64, rating int, notes, submittedAt string) string {
	key := greenhouse.DecisionKey(rating)
	body := ""
	if notes != "" {
		body = "<p>" + html.EscapeString(notes) + "</p>"
	}
	b, _ := json.Marshal(map[string]any{
		"id": id, "decision": map[string]string{"key": key, "label": strings.ToUpper(key)},
		"body": body, "raw_body": notes, "submitted_at": submittedAt,
		"author": "Alice Adams", "candidate_rating_id": rating,
	})
	return string(b)
}

const skipJSON = `{"skip":true}`

// scripted answers responses in order; the last one repeats.
type scripted struct {
	mu        sync.Mutex
	responses []http.HandlerFunc
	calls     int
}

func (s *scripted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	n := s.calls
	s.calls++
	s.mu.Unlock()
	if n >= len(s.responses) {
		n = len(s.responses) - 1
	}
	s.responses[n](w, r)
}

func jsonResp(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}
}

func statusResp(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
}

func signInResp() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/users/sign_in.json", http.StatusFound)
	}
}

// echoFeedback answers the POST with a scorecard carrying the request's
// rating and notes, id 55, in the live-verified shape. Because body is
// built from the same notes, a row equal to the request proves nothing
// about which field the row reads; TestReviewFeedbackRowCarriesServerValues
// does that.
func echoFeedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rating int    `json:"candidate_rating_id"`
		Notes  string `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"scorecard":`+scorecardJSON(55, req.Rating, req.Notes, "2026-10-14T10:00:01-07:00")+`}`)
}

// serveFeedback installs the preflight GET and the submit POST. The POST
// handler rejects any other method so a GET on the submit path fails loudly.
func serveFeedback(f *fakeGreenhouse, preflights []http.HandlerFunc, posts []http.HandlerFunc) {
	pre := &scripted{responses: preflights}
	f.handle(feedbackPreflightPath, func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			signInResp()(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		pre.ServeHTTP(w, r)
	})
	post := &scripted{responses: posts}
	f.handle(feedbackSubmitPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		post.ServeHTTP(w, r)
	})
}

func methodsOf(reqs []seenRequest) []string {
	var out []string
	for _, r := range reqs {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

func postsIn(reqs []seenRequest) []seenRequest {
	var out []seenRequest
	for _, r := range reqs {
		if r.Method == http.MethodPost {
			out = append(out, r)
		}
	}
	return out
}

func TestReviewFeedbackRatingValidatedBeforeNetwork(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{echoFeedback})

	// Missing --rating: Kong rejects it before Run.
	_, _, err := run(t, f, "", "review", "feedback", "2001")
	if err == nil || !strings.Contains(err.Error(), "--rating") {
		t.Fatalf("missing --rating: %v", err)
	}
	for _, bad := range []string{"maybe", "Yes", "3", ""} {
		rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", bad)
		oErr := wantExit(t, err, output.ExitGeneral, "invalid_flags")
		if !strings.Contains(oErr.Hint, "strong_no, no, yes, strong_yes") || !strings.Contains(oErr.Hint, "definitely_not") {
			t.Fatalf("hint should list the four ratings and the alias: %+v", oErr)
		}
		if len(rows) != 0 {
			t.Fatalf("pre-flight errors print no trailer: %v", rows)
		}
	}
	// Two positionals.
	_, _, err = run(t, f, "", "review", "feedback", "2001", "2002", "--rating", "yes")
	if err == nil || !strings.Contains(err.Error(), "unexpected argument") {
		t.Fatalf("two positionals: %v", err)
	}
	// Non-numeric id.
	rows, _, err := run(t, f, "", "review", "feedback", "abc", "--rating", "yes")
	wantExit(t, err, output.ExitGeneral, "invalid_application_id")
	if len(rows) != 0 {
		t.Fatalf("rows: %v", rows)
	}
	if len(f.seen()) != 0 {
		t.Fatalf("nothing may reach the network: %v", methodsOf(f.seen()))
	}
}

func TestReviewFeedbackHappyPath(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{echoFeedback})

	rows, stderr, err := run(t, f, "", "review", "feedback", "2001", "--rating", "strong_yes", "--notes", "Great Example Corp experience.")
	if err != nil {
		t.Fatalf("%v stderr=%s", err, stderr)
	}
	want := []string{"GET " + feedbackPreflightPath, "GET /dashboard", "POST " + feedbackSubmitPath}
	if got := methodsOf(f.seen()); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("request order %v, want %v", got, want)
	}
	reqs := f.seen()
	if reqs[0].XHR != "XMLHttpRequest" || !strings.HasPrefix(reqs[0].Accept, "application/json") {
		t.Fatalf("preflight is a JSON request: %+v", reqs[0])
	}
	post := reqs[2]
	for name, got := range map[string][2]string{
		"Content-Type":     {post.ContentType, "application/json"},
		"Accept":           {post.Accept, "application/json, text/javascript, */*; q=0.01"},
		"X-Requested-With": {post.XHR, "XMLHttpRequest"},
		"X-CSRF-Token":     {post.CSRFToken, testCSRFToken},
		"Cookie":           {post.Cookie, "_session_id=live-session"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s = %q, want %q", name, got[0], got[1])
		}
	}
	if !strings.HasPrefix(post.UserAgent, "greenhouse-cli/") {
		t.Errorf("User-Agent %q", post.UserAgent)
	}
	if post.Body != `{"candidate_rating_id":4,"notes":"Great Example Corp experience.","notes_with_tags":"Great Example Corp experience."}` {
		t.Fatalf("body %s", post.Body)
	}
	if len(rows) != 2 {
		t.Fatalf("want one row and a trailer: %v", rows)
	}
	wantRow := map[string]any{
		"input": "2001", "application_id": float64(2001), "person_id": float64(1001), "scorecard_id": float64(55),
		"rating": "strong_yes", "notes": "Great Example Corp experience.", "submitted_at": "2026-10-14T10:00:01-07:00",
	}
	if fmt.Sprint(rows[0]) != fmt.Sprint(wantRow) {
		t.Fatalf("row\n got %v\nwant %v", rows[0], wantRow)
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
}

func TestReviewFeedbackNotes(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		notes string
	}{
		{"absent", nil, ""},
		{"empty", []string{"--notes", ""}, ""},
		{"quotes and newlines", []string{"--notes", "Said \"ship it\".\nTwo lines."}, "Said \"ship it\".\nTwo lines."},
		{"unicode", []string{"--notes", "Zoë – 日本語 ✓"}, "Zoë – 日本語 ✓"},
		{"mention", []string{"--notes", "@bob please schedule <next> & confirm"}, "@bob please schedule <next> & confirm"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{echoFeedback})
			rows, _, err := run(t, f, "", append([]string{"review", "feedback", "2001", "--rating", "no"}, tt.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(postsIn(f.seen())[0].Body), &body); err != nil {
				t.Fatal(err)
			}
			if body["candidate_rating_id"] != float64(2) || body["notes"] != tt.notes || body["notes_with_tags"] != tt.notes || len(body) != 3 {
				t.Fatalf("body %v", body)
			}
			// The fake echoes the notes back, so this only checks the round trip
			// survives the encoding; the field source is tested elsewhere.
			if rows[0]["notes"] != tt.notes || rows[0]["rating"] != "no" {
				t.Fatalf("row %v", rows[0])
			}
		})
	}
}

func TestReviewFeedbackRowCarriesServerValues(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	// The row reads raw_body, submitted_at, and candidate_rating_id: not the
	// request, not body, not decision.key. Every candidate source carries a
	// different value so the assertion pins the one the code uses.
	serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))},
		[]http.HandlerFunc{jsonResp(200, `{"scorecard":{"id":56,"decision":{"key":"no","label":"No"},"body":"<p>body copy</p>","raw_body":"raw copy","submitted_at":"2026-10-14T11:00:00-07:00","author":"Alice Adams","candidate_rating_id":1}}`)})
	rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes", "--notes", "client copy")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"input": "2001", "application_id": float64(2001), "person_id": float64(1001), "scorecard_id": float64(56),
		"rating": "strong_no", "notes": "raw copy", "submitted_at": "2026-10-14T11:00:00-07:00",
	}
	if fmt.Sprint(rows[0]) != fmt.Sprint(want) {
		t.Fatalf("row\n got %v\nwant %v", rows[0], want)
	}
}

func TestReviewFeedbackNotesFallBackToBodyText(t *testing.T) {
	// A scorecard without raw_body yields its body's plain text as notes.
	for name, sc := range map[string]string{
		"empty raw_body":  `{"id":56,"body":"<p>Para &amp; one</p><p>Para two</p>","raw_body":"","submitted_at":"2026-10-14T11:00:00-07:00","candidate_rating_id":3}`,
		"absent raw_body": `{"id":56,"body":"<p>Para &amp; one</p><p>Para two</p>","submitted_at":"2026-10-14T11:00:00-07:00","candidate_rating_id":3}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{jsonResp(200, `{"scorecard":`+sc+`}`)})
			rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes", "--notes", "Para & one\nPara two")
			if err != nil {
				t.Fatal(err)
			}
			if rows[0]["notes"] != "Para & one\nPara two" || rows[0]["submitted_at"] != "2026-10-14T11:00:00-07:00" {
				t.Fatalf("row %v", rows[0])
			}
			if _, ok := rows[0]["body"]; ok {
				t.Fatalf("row leaks body: %v", rows[0])
			}
		})
	}
}

func TestReviewFeedbackNotReviewable(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveFeedback(f, []http.HandlerFunc{jsonResp(200, skipJSON)}, []http.HandlerFunc{echoFeedback})
	rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
	oErr := wantExit(t, err, output.ExitGeneral, "not_reviewable")
	if oErr.Input != "2001" || !strings.Contains(oErr.Hint, "greenhouse application stages 2001") {
		t.Fatalf("err %+v", oErr)
	}
	if m := meta(t, rows); m["error"] != "not_reviewable" || len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
	if got := methodsOf(f.seen()); fmt.Sprint(got) != fmt.Sprint([]string{"GET " + feedbackPreflightPath}) {
		t.Fatalf("no CSRF fetch and no POST after skip: %v", got)
	}
}

func TestReviewFeedbackPreflightErrors(t *testing.T) {
	tests := []struct {
		name      string
		preflight http.HandlerFunc
		session   string
		wantCode  int
		wantErr   string
	}{
		{"404", statusResp(http.StatusNotFound), "live-session", output.ExitGeneral, "application_not_found"},
		{"500 like the resolver", statusResp(http.StatusInternalServerError), "live-session", output.ExitGeneral, "application_not_found"},
		{"403", statusResp(http.StatusForbidden), "live-session", output.ExitGeneral, "forbidden"},
		{"dead session", nil, "dead-session", output.ExitAuth, "not_authed"},
		{"neither app nor skip", jsonResp(200, `{"pending":false}`), "live-session", output.ExitGeneral, "parse_error"},
		{"app without id", jsonResp(200, `{"app":{"person_id":1001,"submit_scorecard_feedback_path":"/x"}}`), "live-session", output.ExitGeneral, "parse_error"},
		{"app without person_id", jsonResp(200, `{"app":{"id":2001,"submit_scorecard_feedback_path":"/x"}}`), "live-session", output.ExitGeneral, "parse_error"},
		{"app for another id", jsonResp(200, `{"app":{"id":2002,"person_id":1001,"submit_scorecard_feedback_path":"/x"}}`), "live-session", output.ExitGeneral, "parse_error"},
		{"app without submit path", jsonResp(200, `{"app":{"id":2001,"person_id":1001,"current_scorecard":null}}`), "live-session", output.ExitGeneral, "parse_error"},
		{"html instead of json", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>") }, "live-session", output.ExitGeneral, "parse_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, tt.session)
			pre := tt.preflight
			if pre == nil {
				pre = jsonResp(200, preflightJSON("null"))
			}
			serveFeedback(f, []http.HandlerFunc{pre}, []http.HandlerFunc{echoFeedback})
			rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
			wantExit(t, err, tt.wantCode, tt.wantErr)
			if m := meta(t, rows); m["error"] != tt.wantErr {
				t.Fatalf("meta %v", m)
			}
			if len(postsIn(f.seen())) != 0 || f.count("/dashboard") != 0 {
				t.Fatalf("a failed preflight must not POST: %v", methodsOf(f.seen()))
			}
		})
	}
}

func TestReviewFeedbackMissingCSRFMeta(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{echoFeedback})
	f.handle("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><script class="js-metadata" data-key="Greenhouse.userId" data-value="1"></script></head></html>`)
	})
	rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
	oErr := wantExit(t, err, output.ExitGeneral, "parse_error")
	if oErr.Endpoint != "/dashboard" {
		t.Fatalf("err %+v", oErr)
	}
	if m := meta(t, rows); m["error"] != "parse_error" {
		t.Fatalf("meta %v", m)
	}
	if len(postsIn(f.seen())) != 0 {
		t.Fatal("no POST without a token")
	}
}

func TestReviewFeedbackResponseWithoutScorecardID(t *testing.T) {
	for _, body := range []string{`{}`, `{"scorecard":null}`, `{"scorecard":{"raw_body":"x","body":"<p>x</p>","submitted_at":"2026-10-14T11:00:00-07:00","candidate_rating_id":3}}`} {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{jsonResp(200, body)})
		rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
		wantExit(t, err, output.ExitGeneral, "parse_error")
		if m := meta(t, rows); m["error"] != "parse_error" || len(rows) != 1 {
			t.Fatalf("%s: rows %v", body, rows)
		}
	}
}

func TestReviewFeedbackPostRejected(t *testing.T) {
	tests := []struct {
		name     string
		post     http.HandlerFunc
		wantCode int
		wantErr  string
		detail   string
	}{
		{"422 json error", jsonResp(http.StatusUnprocessableEntity, `{"error":"Notes can't be blank"}`), output.ExitGeneral, "http_error", "HTTP 422 from " + feedbackSubmitPath + ": Notes can't be blank"},
		{"422 html page", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(422)
			fmt.Fprint(w, "<html><body>Alice Adams</body></html>")
		}, output.ExitGeneral, "http_error", "HTTP 422 from " + feedbackSubmitPath},
		{"401", statusResp(http.StatusUnauthorized), output.ExitAuth, "not_authed", ""},
		{"sign-in redirect", signInResp(), output.ExitAuth, "not_authed", ""},
		{"403", statusResp(http.StatusForbidden), output.ExitGeneral, "forbidden", ""},
		{"404", statusResp(http.StatusNotFound), output.ExitGeneral, "application_not_found", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{tt.post})
			rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
			oErr := wantExit(t, err, tt.wantCode, tt.wantErr)
			if tt.detail != "" && oErr.Detail != tt.detail {
				t.Fatalf("detail %q, want %q", oErr.Detail, tt.detail)
			}
			if strings.Contains(oErr.Detail, "Alice") {
				t.Fatalf("detail leaks the page: %q", oErr.Detail)
			}
			if m := meta(t, rows); m["error"] != tt.wantErr || len(rows) != 1 {
				t.Fatalf("rows %v", rows)
			}
			if n := len(postsIn(f.seen())); n != 1 {
				t.Fatalf("a definitive rejection is never retried: %d POSTs", n)
			}
			if f.count(feedbackPreflightPath) != 1 {
				t.Fatal("no idempotency check without a retry")
			}
		})
	}
}

func TestReviewFeedbackRetryFindsLandedWrite(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	landed := scorecardJSON(57, 3, "Landed on the first try.", "2026-10-14T10:00:05-07:00")
	serveFeedback(f,
		[]http.HandlerFunc{jsonResp(200, preflightJSON("null")), jsonResp(200, preflightJSON(landed))},
		[]http.HandlerFunc{statusResp(http.StatusServiceUnavailable), func(w http.ResponseWriter, r *http.Request) {
			t.Error("second POST must not happen once the check reports done")
			w.WriteHeader(http.StatusInternalServerError)
		}})
	rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes", "--notes", "Landed on the first try.")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"GET " + feedbackPreflightPath, "GET /dashboard", "POST " + feedbackSubmitPath, "GET " + feedbackPreflightPath}
	if got := methodsOf(f.seen()); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
	if rows[0]["scorecard_id"] != float64(57) || rows[0]["rating"] != "yes" || rows[0]["submitted_at"] != "2026-10-14T10:00:05-07:00" || rows[0]["person_id"] != float64(1001) {
		t.Fatalf("row %v", rows[0])
	}
	if m := meta(t, rows); m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
}

func TestReviewFeedbackRetryUpdatesExistingScorecard(t *testing.T) {
	// A prior rating exists (id 55, "no"). The POST times out at the gateway;
	// the check sees the same id with the requested rating and a later
	// submitted_at, so the write landed.
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	before := scorecardJSON(55, 2, "Earlier note.", "2026-10-13T09:00:00-07:00")
	after := scorecardJSON(55, 4, "Changed my mind.", "2026-10-14T10:00:05-07:00")
	serveFeedback(f,
		[]http.HandlerFunc{jsonResp(200, preflightJSON(before)), jsonResp(200, preflightJSON(after))},
		[]http.HandlerFunc{statusResp(http.StatusGatewayTimeout), echoFeedback})
	rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "strong_yes", "--notes", "Changed my mind.")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(postsIn(f.seen())); n != 1 {
		t.Fatalf("%d POSTs", n)
	}
	if rows[0]["scorecard_id"] != float64(55) || rows[0]["rating"] != "strong_yes" || rows[0]["notes"] != "Changed my mind." {
		t.Fatalf("row %v", rows[0])
	}
}

func TestReviewFeedbackRetryUnchangedScorecardIsNotDone(t *testing.T) {
	// The existing scorecard already carries the requested rating but has
	// not changed, so the check must not claim the write landed; the retry
	// proceeds and succeeds.
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	same := scorecardJSON(55, 3, "Same as before.", "2026-10-13T09:00:00-07:00")
	serveFeedback(f,
		[]http.HandlerFunc{jsonResp(200, preflightJSON(same))},
		[]http.HandlerFunc{statusResp(http.StatusBadGateway), echoFeedback})
	rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes", "--notes", "Same as before.")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(postsIn(f.seen())); n != 2 {
		t.Fatalf("%d POSTs, want a retry", n)
	}
	if f.count(feedbackPreflightPath) != 2 {
		t.Fatal("one preflight and one check")
	}
	if rows[0]["scorecard_id"] != float64(55) || rows[0]["rating"] != "yes" {
		t.Fatalf("row %v", rows[0])
	}
}

func TestReviewFeedbackWriteOutcomeUnknown(t *testing.T) {
	t.Run("budget exhausted, nothing landed", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{statusResp(http.StatusServiceUnavailable)})
		rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
		oErr := wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
		if oErr.Input != "2001" || !strings.Contains(oErr.Hint, "greenhouse application scorecards 2001") || !strings.Contains(oErr.Detail, "503") {
			t.Fatalf("err %+v", oErr)
		}
		// Budget is 3 attempts: 3 POSTs, 1 preflight + 2 checks.
		if n := len(postsIn(f.seen())); n != 3 {
			t.Fatalf("%d POSTs", n)
		}
		if f.count(feedbackPreflightPath) != 3 {
			t.Fatalf("preflight count %d", f.count(feedbackPreflightPath))
		}
		if m := meta(t, rows); m["error"] != "write_outcome_unknown" || len(rows) != 1 {
			t.Fatalf("rows %v", rows)
		}
	})
	t.Run("429 exhausted is unknown, not rate_limited", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{statusResp(http.StatusTooManyRequests)})
		_, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
		wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
	})
	t.Run("check itself fails", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		serveFeedback(f,
			[]http.HandlerFunc{jsonResp(200, preflightJSON("null")), statusResp(http.StatusInternalServerError)},
			[]http.HandlerFunc{statusResp(http.StatusServiceUnavailable), echoFeedback})
		rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
		oErr := wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
		if !strings.Contains(oErr.Hint, "greenhouse application scorecards 2001") {
			t.Fatalf("err %+v", oErr)
		}
		if n := len(postsIn(f.seen())); n != 1 {
			t.Fatalf("no POST after a failed check: %d", n)
		}
		if m := meta(t, rows); m["error"] != "write_outcome_unknown" {
			t.Fatalf("meta %v", m)
		}
	})
	t.Run("application left the review stage mid-retry", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		serveFeedback(f,
			[]http.HandlerFunc{jsonResp(200, preflightJSON("null")), jsonResp(200, skipJSON)},
			[]http.HandlerFunc{statusResp(http.StatusServiceUnavailable), echoFeedback})
		_, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
		wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
		if n := len(postsIn(f.seen())); n != 1 {
			t.Fatalf("%d POSTs", n)
		}
	})
}

func dropConnection(w http.ResponseWriter, r *http.Request) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		panic("response writer cannot hijack")
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		panic(err)
	}
	_ = conn.Close()
}

func truncatedBody(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", "500")
	fmt.Fprint(w, `{"scorecard":{"id":55`)
}

func TestReviewFeedbackPostOutcomeOpenAfterSend(t *testing.T) {
	tests := []struct {
		name string
		post http.HandlerFunc
	}{
		{"500", statusResp(http.StatusInternalServerError)},
		{"connection dropped", dropConnection},
		{"response truncated", truncatedBody},
		{"2xx with a non-JSON body", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html><body>ok</body></html>")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{tt.post, echoFeedback})
			rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
			oErr := wantExit(t, err, output.ExitGeneral, "write_outcome_unknown")
			if oErr.Input != "2001" || !strings.Contains(oErr.Hint, "greenhouse application scorecards 2001") {
				t.Fatalf("err %+v", oErr)
			}
			if n := len(postsIn(f.seen())); n != 1 {
				t.Fatalf("%d POSTs, want 1 (none of these statuses is retried)", n)
			}
			if m := meta(t, rows); m["error"] != "write_outcome_unknown" {
				t.Fatalf("meta %v", m)
			}
		})
	}
}

func TestReviewFeedbackCSRFFetchFailureIsNotUnknown(t *testing.T) {
	tests := []struct {
		name      string
		dashboard http.HandlerFunc
		wantCode  int
		wantErr   string
	}{
		{"503 after retries", statusResp(http.StatusServiceUnavailable), output.ExitGeneral, "http_error"},
		{"connection dropped", dropConnection, output.ExitNetwork, "network_error"},
		{"404", statusResp(http.StatusNotFound), output.ExitGeneral, "not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{echoFeedback})
			f.handle("/dashboard", tt.dashboard)
			rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", "yes")
			oErr := wantExit(t, err, tt.wantCode, tt.wantErr)
			if oErr.Err == "write_outcome_unknown" || strings.Contains(oErr.Hint, "scorecards") {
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

func TestReviewFeedbackTraceRedaction(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{statusResp(http.StatusServiceUnavailable), echoFeedback})
	_, stderr, err := run(t, f, "", "--trace", "review", "feedback", "2001", "--rating", "yes", "--notes", "Alice Adams confidential")
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{testCSRFToken, "live-session", "_session_id", "Alice", "confidential", "candidate_rating_id", "notes"} {
		if strings.Contains(stderr, leak) {
			t.Fatalf("trace leaks %q:\n%s", leak, stderr)
		}
	}
	posts := 0
	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		if strings.Contains(line, `"method":"POST"`) {
			posts++
			if !strings.Contains(line, `"path":"`+feedbackSubmitPath+`"`) {
				t.Errorf("post event %s", line)
			}
		}
	}
	if posts != 2 {
		t.Fatalf("want two POST events (503 then 200), got %d:\n%s", posts, stderr)
	}
}

func TestReviewFeedbackStrongNoAndAliasPostIDOne(t *testing.T) {
	// strong_no is the CLI's name for candidate_rating_id 1; definitely_not
	// (the bundle's name) is accepted as input. Both POST id 1 and the row
	// reads strong_no, matching application scorecards' overall_recommendation.
	for _, rating := range []string{"strong_no", "definitely_not"} {
		t.Run(rating, func(t *testing.T) {
			path := isolate(t)
			f := newFakeGreenhouse(t)
			loggedIn(t, f, path, "live-session")
			serveFeedback(f, []http.HandlerFunc{jsonResp(200, preflightJSON("null"))}, []http.HandlerFunc{echoFeedback})
			rows, _, err := run(t, f, "", "review", "feedback", "2001", "--rating", rating)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal([]byte(postsIn(f.seen())[0].Body), &body); err != nil {
				t.Fatal(err)
			}
			if body["candidate_rating_id"] != float64(1) {
				t.Fatalf("body %v", body)
			}
			if len(rows) != 2 || rows[0]["rating"] != "strong_no" {
				t.Fatalf("rows %v", rows)
			}
		})
	}
}
