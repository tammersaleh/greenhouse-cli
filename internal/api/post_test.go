package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const dashboardWithToken = `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="csrf-token" content="synthetic-csrf-token" /></head><body></body></html>`

func noRetry(context.Context) (bool, error) { return false, nil }

type echoBody struct {
	Rating int    `json:"candidate_rating_id"`
	Notes  string `json:"notes"`
}

func TestPostJSONHeadersBodyAndToken(t *testing.T) {
	f := newFake(t,
		htmlBody(200, dashboardWithToken),
		jsonBody(`{"scorecard":{"id":7}}`),
		jsonBody(`{"scorecard":{"id":8}}`),
	)
	c, _ := newClient(f)
	ctx := context.Background()

	var out struct {
		Scorecard struct {
			ID int64 `json:"id"`
		} `json:"scorecard"`
	}
	body := echoBody{Rating: 3, Notes: "Alice Adams: \"strong\" <b>fit</b>\n@bob ünïcödé"}
	if err := c.PostJSON(ctx, "/applications/review/app_review/2001/submit_scorecard_feedback", body, &out, noRetry); err != nil {
		t.Fatal(err)
	}
	if out.Scorecard.ID != 7 {
		t.Fatalf("decoded %+v", out)
	}
	if len(f.requests) != 2 {
		t.Fatalf("want dashboard GET then POST, got %+v", f.requests)
	}
	dash := f.requests[0]
	if dash.Method != http.MethodGet || dash.URI != "/dashboard" || !strings.HasPrefix(dash.Header.Get("Accept"), "text/html") {
		t.Fatalf("csrf fetch %+v", dash)
	}
	post := f.requests[1]
	if post.Method != http.MethodPost || post.URI != "/applications/review/app_review/2001/submit_scorecard_feedback" {
		t.Fatalf("post %+v", post)
	}
	h := post.Header
	for k, want := range map[string]string{
		"Content-Type":     "application/json",
		"Accept":           "application/json, text/javascript, */*; q=0.01",
		"X-Requested-With": "XMLHttpRequest",
		"X-CSRF-Token":     "synthetic-csrf-token",
		"Cookie":           "_session_id=synthetic-session",
		"User-Agent":       "greenhouse-cli/1.2.3",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	var sent echoBody
	if err := json.Unmarshal(post.Body, &sent); err != nil || sent != body {
		t.Fatalf("body %s (%v), want %+v", post.Body, err, body)
	}

	// The token is cached: a second POST does not refetch the dashboard.
	if err := c.PostJSON(ctx, "/x", body, &out, noRetry); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 3 || f.requests[2].Method != http.MethodPost || f.requests[2].Header.Get("X-CSRF-Token") != "synthetic-csrf-token" {
		t.Fatalf("second post refetched or lost the token: %+v", f.requests)
	}
}

func TestPostJSONMissingCSRFMeta(t *testing.T) {
	f := newFake(t, htmlBody(200, `<html><head><meta name="viewport" content="x"></head></html>`))
	c, _ := newClient(f)
	err := c.PostJSON(context.Background(), "/x", echoBody{}, nil, noRetry)
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Endpoint != "/dashboard" {
		t.Fatalf("got %v, want ParseError on /dashboard", err)
	}
	var ns *NotSentError
	if !errors.As(err, &ns) {
		t.Fatalf("a CSRF failure must say nothing was sent: %v", err)
	}
	if got := ClassifyError(err); got.Err != "parse_error" {
		t.Fatalf("classified %+v", got)
	}
	if len(f.requests) != 1 {
		t.Fatalf("nothing may be posted without a token: %+v", f.requests)
	}
}

func TestPostJSONCSRFFetchNotAuthed(t *testing.T) {
	f := newFake(t, redirect("/users/sign_in"))
	c, _ := newClient(f)
	err := c.PostJSON(context.Background(), "/x", echoBody{}, nil, noRetry)
	var ae *AuthError
	var ns *NotSentError
	if !errors.As(err, &ae) || !errors.As(err, &ns) {
		t.Fatalf("got %v, want AuthError wrapped in NotSentError", err)
	}
	if got := ClassifyError(err); got.Err != "not_authed" {
		t.Fatalf("classified %+v", got)
	}
	if len(f.requests) != 1 {
		t.Fatalf("no POST after a dead session: %+v", f.requests)
	}
}

func TestPostJSONErrorsAfterSendAreNotNotSent(t *testing.T) {
	f := newFake(t, htmlBody(200, dashboardWithToken), jsonStatus(422, `{"error":"x"}`))
	c, _ := newClient(f)
	err := c.PostJSON(context.Background(), "/x", echoBody{}, nil, noRetry)
	var ns *NotSentError
	if errors.As(err, &ns) {
		t.Fatalf("a POST that reached the server is never NotSentError: %v", err)
	}
}

func TestGetLeavesDetailEmpty(t *testing.T) {
	f := newFake(t, jsonStatus(422, `{"error":"server words"}`))
	c, _ := newClient(f)
	_, err := c.Get(context.Background(), "/x", ModeJSON)
	var he *HTTPError
	if !errors.As(err, &he) || he.Detail != "" || he.Error() != "HTTP 422 from /x" {
		t.Fatalf("GET must not attach a body excerpt: %v", err)
	}
}

func TestPostJSONRetryStopsWhenHookReportsDone(t *testing.T) {
	f := newFake(t,
		htmlBody(200, dashboardWithToken),
		status(http.StatusServiceUnavailable),
		jsonBody(`{"never":"posted"}`),
	)
	c, slept := newClient(f)
	calls := 0
	hook := func(context.Context) (bool, error) {
		calls++
		return true, nil
	}
	var out map[string]any
	err := c.PostJSON(context.Background(), "/x", echoBody{}, &out, hook)
	if !errors.Is(err, ErrAlreadyDone) {
		t.Fatalf("got %v, want ErrAlreadyDone", err)
	}
	if calls != 1 {
		t.Fatalf("hook called %d times, want 1", calls)
	}
	if out != nil {
		t.Fatalf("out must stay untouched when nothing was decoded: %v", out)
	}
	posts := 0
	for _, r := range f.requests {
		if r.Method == http.MethodPost {
			posts++
		}
	}
	if posts != 1 {
		t.Fatalf("want exactly one POST, got %d in %+v", posts, f.requests)
	}
	if len(*slept) != 1 {
		t.Fatalf("one backoff before the check, got %v", *slept)
	}
}

func TestPostJSONRetryContinuesWhenHookReportsNotDone(t *testing.T) {
	f := newFake(t,
		htmlBody(200, dashboardWithToken),
		status(http.StatusBadGateway),
		status(http.StatusServiceUnavailable),
		jsonBody(`{"ok":true}`),
	)
	c, _ := newClient(f)
	calls := 0
	hook := func(context.Context) (bool, error) {
		calls++
		return false, nil
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.PostJSON(context.Background(), "/x", echoBody{}, &out, hook); err != nil || !out.OK {
		t.Fatalf("err %v out %+v", err, out)
	}
	if calls != 2 {
		t.Fatalf("hook runs before every retry: %d", calls)
	}
	if len(f.requests) != 4 {
		t.Fatalf("requests %+v", f.requests)
	}
}

func TestPostJSONRetryExhaustedAndHookError(t *testing.T) {
	// Budget of 3 attempts, all 503: hook runs twice, result is HTTPError 503.
	f := newFake(t, htmlBody(200, dashboardWithToken), status(http.StatusServiceUnavailable))
	c, _ := newClient(f)
	calls := 0
	err := c.PostJSON(context.Background(), "/x", echoBody{}, nil, func(context.Context) (bool, error) {
		calls++
		return false, nil
	})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusServiceUnavailable {
		t.Fatalf("got %v", err)
	}
	if calls != 2 {
		t.Fatalf("hook calls %d", calls)
	}

	// A hook error aborts before the next POST and is returned as-is.
	f2 := newFake(t, htmlBody(200, dashboardWithToken), status(http.StatusTooManyRequests))
	c2, _ := newClient(f2)
	boom := errors.New("check failed")
	err = c2.PostJSON(context.Background(), "/x", echoBody{}, nil, func(context.Context) (bool, error) { return false, boom })
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want the hook's error", err)
	}
	if len(f2.requests) != 2 {
		t.Fatalf("no POST after a failed check: %+v", f2.requests)
	}
}

func TestPostJSONStatusClassification(t *testing.T) {
	tests := []struct {
		name string
		resp func(http.ResponseWriter)
		want string
	}{
		{"401", status(http.StatusUnauthorized), "not_authed"},
		{"sign-in redirect", redirect("https://app6.greenhouse.io/users/sign_in"), "not_authed"},
		{"403", status(http.StatusForbidden), "forbidden"},
		{"404", status(http.StatusNotFound), "not_found"},
		{"422", jsonStatus(http.StatusUnprocessableEntity, `{"error":"rating required"}`), "http_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake(t, htmlBody(200, dashboardWithToken), tt.resp)
			c, _ := newClient(f)
			err := c.PostJSON(context.Background(), "/x", echoBody{}, nil, noRetry)
			if got := ClassifyError(err); got.Err != tt.want {
				t.Fatalf("got %+v, want %s", got, tt.want)
			}
			if len(f.requests) != 2 {
				t.Fatalf("a definitive status is never retried: %+v", f.requests)
			}
		})
	}
}

func TestPostJSONSanitizedDetail(t *testing.T) {
	long := strings.Repeat("x", 500)
	tests := []struct {
		name string
		resp func(http.ResponseWriter)
		want string
	}{
		{"json error", jsonStatus(422, `{"error":"rating required"}`), "HTTP 422 from /x: rating required"},
		{"json message", jsonStatus(422, `{"message":"nope","other":"ignored"}`), "HTTP 422 from /x: nope"},
		{"json without known field", jsonStatus(422, `{"errors":["a"]}`), "HTTP 422 from /x"},
		{"plain text", textStatus(400, "bad request body"), "HTTP 400 from /x: bad request body"},
		{"html page is dropped", htmlBody(422, `<html><body><h1>Error</h1><p>Alice Adams</p></body></html>`), "HTTP 422 from /x"},
		{"untyped html body is dropped", textStatus(422, `<!DOCTYPE html><html>`), "HTTP 422 from /x"},
		{"capped", textStatus(400, long), "HTTP 400 from /x: " + long[:200]},
		{"json error capped", jsonStatus(422, `{"error":"`+long+`"}`), "HTTP 422 from /x: " + long[:200]},
		{"cap lands on a rune boundary", textStatus(400, strings.Repeat("x", 199)+"日本"), "HTTP 400 from /x: " + strings.Repeat("x", 199)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake(t, htmlBody(200, dashboardWithToken), tt.resp)
			c, _ := newClient(f)
			err := c.PostJSON(context.Background(), "/x", echoBody{}, nil, noRetry)
			var he *HTTPError
			if !errors.As(err, &he) {
				t.Fatalf("got %v", err)
			}
			if he.Error() != tt.want {
				t.Fatalf("got %q\nwant %q", he.Error(), tt.want)
			}
			if got := ClassifyError(err); got.Detail != tt.want {
				t.Fatalf("classified detail %q", got.Detail)
			}
		})
	}
}

func TestPostJSONResponseNotJSON(t *testing.T) {
	f := newFake(t, htmlBody(200, dashboardWithToken), htmlBody(200, `<html>ok</html>`))
	c, _ := newClient(f)
	var out map[string]any
	err := c.PostJSON(context.Background(), "/x", echoBody{}, &out, noRetry)
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Endpoint != "/x" {
		t.Fatalf("got %v", err)
	}
}

func TestPostJSONTraceCarriesNoTokenOrBody(t *testing.T) {
	f := newFake(t, htmlBody(200, dashboardWithToken), status(http.StatusServiceUnavailable), jsonBody(`{"ok":true}`))
	c, _ := newClient(f)
	var buf bytes.Buffer
	ctx := WithTracer(context.Background(), NewJSONLinesTracer(&buf))
	body := echoBody{Rating: 4, Notes: "Alice Adams secret note"}
	if err := c.PostJSON(ctx, "/applications/review/app_review/2001/submit_scorecard_feedback", body, nil, noRetry); err != nil {
		t.Fatal(err)
	}
	trace := buf.String()
	for _, leak := range []string{"synthetic-csrf-token", "synthetic-session", "_session_id", "Alice", "secret", "candidate_rating_id", "csrf"} {
		if strings.Contains(trace, leak) {
			t.Fatalf("trace leaks %q: %s", leak, trace)
		}
	}
	lines := strings.Split(strings.TrimSpace(trace), "\n")
	if len(lines) != 3 {
		t.Fatalf("want dashboard GET + two POST attempts, got %q", trace)
	}
	if !strings.Contains(lines[0], `"method":"GET"`) || !strings.Contains(lines[0], `"path":"/dashboard"`) {
		t.Errorf("first event: %s", lines[0])
	}
	for i, want := range []string{`"status":503`, `"status":200`} {
		l := lines[i+1]
		if !strings.Contains(l, `"method":"POST"`) || !strings.Contains(l, `"path":"/applications/review/app_review/2001/submit_scorecard_feedback"`) || !strings.Contains(l, want) {
			t.Errorf("post event %d: %s", i+1, l)
		}
	}
}

func TestParseCSRFToken(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
		ok   bool
	}{
		{"content before name", `<meta content="tok-1" name="csrf-token">`, "tok-1", true},
		{"entities decoded once", `<meta name="csrf-token" content="a&amp;b&#61;c">`, "a&b=c", true},
		{"other metas ignored", `<meta name="csrf-param" content="authenticity_token"><meta name="csrf-token" content="tok-2">`, "tok-2", true},
		{"empty content", `<meta name="csrf-token" content="">`, "", false},
		{"missing", `<meta name="viewport" content="x">`, "", false},
		{"not html", `{"json":true}`, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseCSRFToken([]byte(tt.body))
			if got != tt.want || ok != tt.ok {
				t.Fatalf("got %q %v, want %q %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func jsonStatus(code int, s string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(s))
	}
}

func textStatus(code int, s string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(s))
	}
}

func TestPostFormHeadersBodyAndRetry(t *testing.T) {
	f := newFake(t,
		htmlBody(200, dashboardWithToken),
		status(http.StatusServiceUnavailable),
		jsonBody(`{"status":"success","url":"https://grnh.se/abc"}`),
	)
	c, slept := newClient(f)
	form := url.Values{}
	form.Set("greenhouse_job_application_id", "4712768006")
	form.Set("user_id", "")
	form.Set("source_id", "4000008006")
	var out struct {
		Status string `json:"status"`
		URL    string `json:"url"`
	}
	if err := c.PostForm(context.Background(), "/sourcing/tracking_links", form, &out); err != nil {
		t.Fatal(err)
	}
	if out.Status != "success" || out.URL != "https://grnh.se/abc" {
		t.Fatalf("decoded %+v", out)
	}
	if len(f.requests) != 3 || f.requests[1].Method != http.MethodPost || f.requests[2].Method != http.MethodPost {
		t.Fatalf("want dashboard GET then two POSTs (503, 200): %+v", f.requests)
	}
	if len(*slept) != 1 {
		t.Fatalf("one backoff between the POSTs, got %v", *slept)
	}
	for _, post := range f.requests[1:] {
		for k, want := range map[string]string{
			"Content-Type":     "application/x-www-form-urlencoded",
			"Accept":           "application/json, text/javascript, */*; q=0.01",
			"X-Requested-With": "XMLHttpRequest",
			"X-CSRF-Token":     "synthetic-csrf-token",
			"Cookie":           "_session_id=synthetic-session",
		} {
			if got := post.Header.Get(k); got != want {
				t.Errorf("%s = %q, want %q", k, got, want)
			}
		}
		sent, err := url.ParseQuery(string(post.Body))
		if err != nil {
			t.Fatal(err)
		}
		if len(sent) != 3 || sent.Get("greenhouse_job_application_id") != "4712768006" || sent.Get("source_id") != "4000008006" {
			t.Fatalf("body %q", post.Body)
		}
		if v, ok := sent["user_id"]; !ok || len(v) != 1 || v[0] != "" {
			t.Fatalf("user_id must be sent empty, not omitted: %q", post.Body)
		}
	}
}

func TestPostFormNonJSONAndCSRFFailure(t *testing.T) {
	f := newFake(t, htmlBody(200, dashboardWithToken), htmlBody(200, "<html>ok</html>"))
	c, _ := newClient(f)
	var out map[string]any
	err := c.PostForm(context.Background(), "/x", url.Values{"a": {"b"}}, &out)
	var pe *ParseError
	var ns *NotSentError
	if !errors.As(err, &pe) || errors.As(err, &ns) {
		t.Fatalf("a 2xx non-JSON body is a ParseError after sending: %v", err)
	}

	f = newFake(t, redirect("/users/sign_in"))
	c, _ = newClient(f)
	err = c.PostForm(context.Background(), "/x", url.Values{"a": {"b"}}, &out)
	var ae *AuthError
	if !errors.As(err, &ae) || !errors.As(err, &ns) || len(f.requests) != 1 {
		t.Fatalf("got %v after %d requests, want AuthError in NotSentError with no POST", err, len(f.requests))
	}
}

func TestPostJSONOnceNeverReplays(t *testing.T) {
	tests := []struct {
		name string
		resp func(http.ResponseWriter)
		want string
	}{
		{"503", status(http.StatusServiceUnavailable), "http_error"},
		{"502", status(http.StatusBadGateway), "http_error"},
		{"429", status(http.StatusTooManyRequests), "rate_limited"},
		{"cloudflare challenge", htmlBody(503, "<html><title>Just a moment...</title></html>"), "rate_limited"},
		{"retry later body", htmlBody(200, "Retry later\n"), "rate_limited"},
		{"422", jsonStatus(http.StatusUnprocessableEntity, `{"error":"nope"}`), "http_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake(t, htmlBody(200, dashboardWithToken), tt.resp)
			c, _ := newClient(f)
			err := c.PostJSONOnce(context.Background(), "/x", echoBody{}, nil)
			if got := ClassifyError(err); got.Err != tt.want {
				t.Fatalf("got %+v, want %s", got, tt.want)
			}
			var notSent *NotSentError
			if errors.As(err, &notSent) {
				t.Fatalf("the POST was sent: %v", err)
			}
			posts := 0
			for _, r := range f.requests {
				if r.Method == http.MethodPost {
					posts++
				}
			}
			if posts != 1 || len(f.requests) != 2 {
				t.Fatalf("want the dashboard GET and exactly one POST: %+v", f.requests)
			}
		})
	}
}

func TestPostJSONOnceSuccessAndHeaders(t *testing.T) {
	f := newFake(t, htmlBody(200, dashboardWithToken), jsonBody(`{"status":"success"}`))
	c, _ := newClient(f)
	var out map[string]any
	if err := c.PostJSONOnce(context.Background(), "/x", echoBody{Rating: 3, Notes: "n"}, &out); err != nil {
		t.Fatal(err)
	}
	if out["status"] != "success" {
		t.Fatalf("decoded %v", out)
	}
	post := f.requests[1]
	if post.Header.Get("Content-Type") != "application/json" || post.Header.Get("X-CSRF-Token") != "synthetic-csrf-token" || post.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		t.Fatalf("headers %v", post.Header)
	}
	if string(post.Body) != `{"candidate_rating_id":3,"notes":"n"}` {
		t.Fatalf("body %s", post.Body)
	}
}

// The server's error body can quote the request, so a once POST keeps it
// out of the error.
func TestPostJSONOnceErrorCarriesNoBodyExcerpt(t *testing.T) {
	for _, resp := range []func(http.ResponseWriter){
		jsonStatus(422, `{"error":"notes Alice Adams secret is invalid"}`),
		textStatus(400, "Alice Adams secret"),
	} {
		f := newFake(t, htmlBody(200, dashboardWithToken), resp)
		c, _ := newClient(f)
		err := c.PostJSONOnce(context.Background(), "/x", echoBody{Notes: "Alice Adams secret"}, nil)
		var he *HTTPError
		if !errors.As(err, &he) || he.Detail != "" || strings.Contains(err.Error(), "Alice") {
			t.Fatalf("got %v", err)
		}
	}
}

func TestPostJSONOnceCSRFFailureIsNotSent(t *testing.T) {
	f := newFake(t, htmlBody(200, "<html><head></head></html>"))
	c, _ := newClient(f)
	err := c.PostJSONOnce(context.Background(), "/x", echoBody{}, nil)
	var notSent *NotSentError
	if !errors.As(err, &notSent) || len(f.requests) != 1 {
		t.Fatalf("got %v, requests %+v", err, f.requests)
	}
}
