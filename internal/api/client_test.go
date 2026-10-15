package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

type seen struct {
	Method string
	URI    string
	Header http.Header
	Body   []byte
}

// fake serves scripted responses in order; the last one repeats.
type fake struct {
	srv       *httptest.Server
	mu        sync.Mutex
	requests  []seen
	responses []func(w http.ResponseWriter)
}

func newFake(t *testing.T, responses ...func(w http.ResponseWriter)) *fake {
	t.Helper()
	f := &fake{responses: responses}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, seen{Method: r.Method, URI: r.URL.RequestURI(), Header: r.Header.Clone(), Body: body})
		n := len(f.requests) - 1
		f.mu.Unlock()
		if n >= len(f.responses) {
			n = len(f.responses) - 1
		}
		f.responses[n](w)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func status(code int) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { w.WriteHeader(code) }
}

func jsonBody(s string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(s))
	}
}

func htmlBody(code int, s string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(s))
	}
}

func redirect(location string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusFound)
	}
}

func retryAfter(code int, after string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Retry-After", after)
		w.WriteHeader(code)
	}
}

// newClient returns a client whose sleeps are recorded instead of taken.
func newClient(f *fake, opts ...Option) (*Client, *[]time.Duration) {
	var slept []time.Duration
	opts = append([]Option{WithRetry(3, 10*time.Millisecond), WithVersion("1.2.3")}, opts...)
	c := New(f.srv.URL, "synthetic-session", opts...)
	c.sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}
	return c, &slept
}

func TestHeadersByMode(t *testing.T) {
	f := newFake(t, jsonBody(`{"ok":true}`))
	c, _ := newClient(f)
	ctx := context.Background()

	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.GetJSON(ctx, "/sdash/1/stages_for_pipeline?x=1", &out); err != nil || !out.OK {
		t.Fatalf("GetJSON: %v %+v", err, out)
	}
	h := f.requests[0].Header
	if got := h.Get("Cookie"); got != "_session_id=synthetic-session" {
		t.Errorf("Cookie %q", got)
	}
	if got := h.Get("Accept"); got != "application/json, text/javascript, */*; q=0.01" {
		t.Errorf("Accept %q", got)
	}
	if got := h.Get("X-Requested-With"); got != "XMLHttpRequest" {
		t.Errorf("X-Requested-With %q", got)
	}
	if got := h.Get("User-Agent"); got != "greenhouse-cli/1.2.3" {
		t.Errorf("User-Agent %q", got)
	}
	if f.requests[0].URI != "/sdash/1/stages_for_pipeline?x=1" || f.requests[0].Method != http.MethodGet {
		t.Errorf("request %+v", f.requests[0])
	}

	if _, err := c.GetHTML(ctx, "/dashboard"); err != nil {
		t.Fatal(err)
	}
	h = f.requests[1].Header
	if h.Get("X-Requested-With") != "" || strings.Contains(h.Get("Accept"), "application/json") {
		t.Errorf("HTML mode sent XHR headers: %v", h)
	}
	if h.Get("Cookie") != "_session_id=synthetic-session" {
		t.Errorf("HTML Cookie %q", h.Get("Cookie"))
	}
}

func TestSignInRedirectIsNotAuthed(t *testing.T) {
	locations := []string{
		"/users/sign_in",
		"/users/sign_in/",
		"/users/sign_in.json",
		"https://app6.greenhouse.io/users/sign_in?return_to=%2Fdashboard",
	}
	for _, loc := range locations {
		f := newFake(t, redirect(loc))
		c, _ := newClient(f)
		_, err := c.Get(context.Background(), "/dashboard", ModeHTML)
		var authErr *AuthError
		if !errors.As(err, &authErr) {
			t.Errorf("%s: got %v, want AuthError", loc, err)
		}
		if len(f.requests) != 1 {
			t.Errorf("%s: auth failures must not retry, got %d requests", loc, len(f.requests))
		}
	}
}

func TestOtherRedirectIsReturned(t *testing.T) {
	f := newFake(t, redirect("https://app6.greenhouse.io/people/42?application_id=7"))
	c, _ := newClient(f)
	resp, err := c.Get(context.Background(), "/applications/7", ModeHTML)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusFound || resp.Header.Get("Location") != "https://app6.greenhouse.io/people/42?application_id=7" {
		t.Fatalf("resp %+v", resp)
	}
	// The JSON and HTML helpers want a 2xx.
	var he *HTTPError
	if err := c.GetJSON(context.Background(), "/applications/7", nil); !errors.As(err, &he) || he.Status != http.StatusFound {
		t.Fatalf("GetJSON on redirect: %v", err)
	}
}

func TestStatusClassification(t *testing.T) {
	tests := []struct {
		name string
		code int
		want any
	}{
		{"401", http.StatusUnauthorized, &AuthError{}},
		{"403", http.StatusForbidden, &ForbiddenError{}},
		{"404", http.StatusNotFound, &NotFoundError{}},
		{"500", http.StatusInternalServerError, &HTTPError{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake(t, status(tt.code))
			c, _ := newClient(f)
			_, err := c.Get(context.Background(), "/x", ModeJSON)
			switch tt.want.(type) {
			case *AuthError:
				var e *AuthError
				if !errors.As(err, &e) {
					t.Fatalf("got %v", err)
				}
			case *ForbiddenError:
				var e *ForbiddenError
				if !errors.As(err, &e) || e.Endpoint != "/x" {
					t.Fatalf("got %v", err)
				}
			case *NotFoundError:
				var e *NotFoundError
				if !errors.As(err, &e) || e.Endpoint != "/x" {
					t.Fatalf("got %v", err)
				}
			case *HTTPError:
				var e *HTTPError
				if !errors.As(err, &e) || e.Status != tt.code {
					t.Fatalf("got %v", err)
				}
			}
			if len(f.requests) != 1 {
				t.Fatalf("%d requests, want 1", len(f.requests))
			}
		})
	}
}

func TestRetryThenSuccess(t *testing.T) {
	f := newFake(t, retryAfter(http.StatusTooManyRequests, "2"), status(http.StatusServiceUnavailable), jsonBody(`{"n":1}`))
	c, slept := newClient(f)
	var out map[string]int
	if err := c.GetJSON(context.Background(), "/x", &out); err != nil || out["n"] != 1 {
		t.Fatalf("got %v %v", out, err)
	}
	if len(f.requests) != 3 {
		t.Fatalf("%d requests", len(f.requests))
	}
	if len(*slept) != 2 || (*slept)[0] != 2*time.Second {
		t.Fatalf("Retry-After not honored: slept %v", *slept)
	}
	if (*slept)[1] <= 0 || (*slept)[1] > time.Second {
		t.Fatalf("backoff out of range: %v", (*slept)[1])
	}
}

func TestRetryExhausted(t *testing.T) {
	t.Run("429 is rate_limited", func(t *testing.T) {
		f := newFake(t, status(http.StatusTooManyRequests))
		c, _ := newClient(f)
		_, err := c.Get(context.Background(), "/x", ModeJSON)
		var rl *RateLimitError
		if !errors.As(err, &rl) || rl.Attempts != 3 || rl.Endpoint != "/x" {
			t.Fatalf("got %v", err)
		}
		if len(f.requests) != 3 {
			t.Fatalf("%d requests", len(f.requests))
		}
		if ClassifyError(err).Code != output.ExitRateLimit {
			t.Fatal("exit code")
		}
	})
	for _, code := range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(fmt.Sprintf("%d is http_error", code), func(t *testing.T) {
			f := newFake(t, status(code))
			c, _ := newClient(f)
			_, err := c.Get(context.Background(), "/x", ModeJSON)
			var he *HTTPError
			if !errors.As(err, &he) || he.Status != code {
				t.Fatalf("got %v", err)
			}
			if len(f.requests) != 3 {
				t.Fatalf("%d requests", len(f.requests))
			}
		})
	}
}

func TestRetryDelay(t *testing.T) {
	c := New("http://x", "s", WithRetry(5, time.Second))
	for attempt := 1; attempt <= 3; attempt++ {
		d := time.Second * time.Duration(1<<uint(attempt-1))
		lo, hi := d-d/4, d+d/4
		for range 20 {
			got := c.retryDelay(attempt, &retryable{status: 503})
			if got < lo || got > hi {
				t.Fatalf("attempt %d: %v outside [%v, %v]", attempt, got, lo, hi)
			}
		}
	}
	if got := c.retryDelay(20, &retryable{status: 503}); got > maxRetryDelay+maxRetryDelay/4 || got < maxRetryDelay-maxRetryDelay/4 {
		t.Fatalf("deep attempt not capped: %v", got)
	}
	if got := c.retryDelay(1, &retryable{status: 429, retryAfter: 7 * time.Second}); got != 7*time.Second {
		t.Fatalf("Retry-After ignored: %v", got)
	}
	if got := c.retryDelay(1, &retryable{status: 429, retryAfter: 120 * time.Second}); got != maxRetryDelay {
		t.Fatalf("Retry-After not capped: %v", got)
	}
	if got := c.retryDelay(1, &retryable{status: 429, retryAfter: -time.Second}); got < 750*time.Millisecond || got > 1250*time.Millisecond {
		t.Fatalf("negative Retry-After must fall back to backoff: %v", got)
	}
	if got := New("http://x", "s", WithRetry(2, 0)).retryDelay(1, nil); got != 0 {
		t.Fatalf("zero base delay must not sleep: %v", got)
	}
}

func TestRetryAfterHTTPDate(t *testing.T) {
	f := newFake(t, retryAfter(http.StatusServiceUnavailable, time.Now().Add(5*time.Second).UTC().Format(http.TimeFormat)), jsonBody(`{}`))
	c, slept := newClient(f)
	if err := c.GetJSON(context.Background(), "/x", nil); err != nil {
		t.Fatal(err)
	}
	if len(*slept) != 1 || (*slept)[0] < 3*time.Second || (*slept)[0] > 5*time.Second {
		t.Fatalf("HTTP-date Retry-After: slept %v", *slept)
	}
}

func TestSleepCancelled(t *testing.T) {
	f := newFake(t, status(http.StatusTooManyRequests))
	c := New(f.srv.URL, "s", WithRetry(3, time.Hour))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := c.Get(ctx, "/x", ModeJSON)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if len(f.requests) != 1 {
		t.Fatalf("%d requests; an expired context must stop the retry loop during backoff", len(f.requests))
	}
	if ClassifyError(err).Err != "timeout" {
		t.Fatalf("classified as %s", ClassifyError(err).Err)
	}
}

const challenge = `<!DOCTYPE html><html><head><title>Just a moment...</title></head><body>Checking your browser</body></html>`

func TestCloudflareChallenge(t *testing.T) {
	t.Run("retried then success", func(t *testing.T) {
		f := newFake(t, htmlBody(http.StatusOK, challenge), htmlBody(http.StatusForbidden, challenge), jsonBody(`{"n":2}`))
		c, _ := newClient(f)
		var out map[string]int
		if err := c.GetJSON(context.Background(), "/x", &out); err != nil || out["n"] != 2 {
			t.Fatalf("got %v %v", out, err)
		}
		if len(f.requests) != 3 {
			t.Fatalf("%d requests", len(f.requests))
		}
	})
	t.Run("exhausted is rate_limited", func(t *testing.T) {
		f := newFake(t, htmlBody(http.StatusServiceUnavailable, challenge))
		c, _ := newClient(f)
		_, err := c.Get(context.Background(), "/x", ModeHTML)
		var rl *RateLimitError
		if !errors.As(err, &rl) {
			t.Fatalf("got %v", err)
		}
	})
}

func textBody(code int, s string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(s))
	}
}

func TestRetryLaterBody(t *testing.T) {
	t.Run("retried then success", func(t *testing.T) {
		f := newFake(t, textBody(http.StatusOK, "Retry later\n"), textBody(http.StatusOK, "Retry later"), jsonBody(`{"n":2}`))
		c, _ := newClient(f)
		var out map[string]int
		if err := c.GetJSON(context.Background(), "/x", &out); err != nil || out["n"] != 2 {
			t.Fatalf("got %v %v", out, err)
		}
		if len(f.requests) != 3 {
			t.Fatalf("%d requests", len(f.requests))
		}
	})
	t.Run("exhausted is rate_limited", func(t *testing.T) {
		f := newFake(t, textBody(http.StatusOK, "Retry later\n"))
		c, _ := newClient(f)
		_, err := c.Get(context.Background(), "/x", ModeHTML)
		var rl *RateLimitError
		if !errors.As(err, &rl) {
			t.Fatalf("got %v", err)
		}
		if ClassifyError(err).Err != "rate_limited" {
			t.Fatalf("classified as %s", ClassifyError(err).Err)
		}
		if len(f.requests) != 3 {
			t.Fatalf("%d requests", len(f.requests))
		}
	})
	t.Run("longer text is not retried", func(t *testing.T) {
		f := newFake(t, textBody(http.StatusOK, "Retry later, the page moved"))
		c, _ := newClient(f)
		resp, err := c.Get(context.Background(), "/x", ModeHTML)
		if err != nil || resp == nil || len(f.requests) != 1 {
			t.Fatalf("got %v %v after %d requests", resp, err, len(f.requests))
		}
	})
}

func TestJSONEndpointAnsweringHTMLIsParseError(t *testing.T) {
	f := newFake(t, htmlBody(http.StatusOK, `<!DOCTYPE html><html><body>Welcome</body></html>`))
	c, _ := newClient(f)
	var out map[string]any
	err := c.GetJSON(context.Background(), "/x", &out)
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Endpoint != "/x" {
		t.Fatalf("got %v", err)
	}
	if len(f.requests) != 1 {
		t.Fatalf("plain HTML must not retry: %d requests", len(f.requests))
	}
}

func TestTraceCarriesNoCookie(t *testing.T) {
	f := newFake(t, status(http.StatusTooManyRequests), jsonBody(`{}`))
	c, _ := newClient(f)
	var buf bytes.Buffer
	ctx := WithTracer(context.Background(), NewJSONLinesTracer(&buf))
	if err := c.GetJSON(ctx, "/sdash/4563558006/pipeline_tasks", nil); err != nil {
		t.Fatal(err)
	}
	trace := buf.String()
	if strings.Contains(trace, "synthetic-session") || strings.Contains(trace, "_session_id") {
		t.Fatalf("trace leaks the cookie: %s", trace)
	}
	lines := strings.Split(strings.TrimSpace(trace), "\n")
	if len(lines) != 2 {
		t.Fatalf("want one event per attempt, got %q", trace)
	}
	for _, want := range []string{`"kind":"http"`, `"method":"GET"`, `"path":"/sdash/4563558006/pipeline_tasks"`, `"status":429`, `"attempt":1`, `"latency_ms"`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("first event lacks %s: %s", want, lines[0])
		}
	}
	if !strings.Contains(lines[1], `"attempt":2`) || !strings.Contains(lines[1], `"status":200`) {
		t.Errorf("second event: %s", lines[1])
	}
}

func TestNetworkErrorExit4(t *testing.T) {
	f := newFake(t, status(200))
	url := f.srv.URL
	f.srv.Close()
	c := New(url, "s", WithRetry(1, 0))
	_, err := c.Get(context.Background(), "/x", ModeJSON)
	if err == nil {
		t.Fatal("expected error")
	}
	if got := ClassifyError(err); got.Err != "network_error" || got.Code != output.ExitNetwork {
		t.Fatalf("got %+v", got)
	}
}

func TestClassifyError(t *testing.T) {
	tests := []struct {
		err  error
		code string
		exit int
	}{
		{&AuthError{Detail: "x"}, "not_authed", output.ExitAuth},
		{&ForbiddenError{Endpoint: "/x"}, "forbidden", output.ExitGeneral},
		{&RateLimitError{Endpoint: "/x", Attempts: 3}, "rate_limited", output.ExitRateLimit},
		{&ParseError{Endpoint: "/x", Err: errors.New("bad")}, "parse_error", output.ExitGeneral},
		{&HTTPError{Status: 500, Endpoint: "/x"}, "http_error", output.ExitGeneral},
		{&NotFoundError{Endpoint: "/x"}, "not_found", output.ExitGeneral},
		{context.DeadlineExceeded, "timeout", output.ExitGeneral},
		{errors.New("other"), "unknown_error", output.ExitGeneral},
	}
	for _, tt := range tests {
		got := ClassifyError(tt.err)
		if got.Err != tt.code || got.Code != tt.exit {
			t.Errorf("%v: got %s/%d want %s/%d", tt.err, got.Err, got.Code, tt.code, tt.exit)
		}
	}
	if hint := ClassifyError(&AuthError{}).Hint; !strings.Contains(hint, "greenhouse auth login --chrome") {
		t.Errorf("auth hint %q", hint)
	}
}

func TestIsSignInLocation(t *testing.T) {
	tests := map[string]bool{
		"/users/sign_in":      true,
		"/users/sign_in/":     true,
		"/users/sign_in.json": true,
		"https://app6.greenhouse.io/users/sign_in?x=1": true,
		"/people/1?application_id=2":                   false,
		"/users/sign_in_help":                          false,
		"":                                             false,
		"::bad url":                                    false,
	}
	for loc, want := range tests {
		if got := isSignInLocation(loc); got != want {
			t.Errorf("%q: got %v want %v", loc, got, want)
		}
	}
}

func TestRetryableStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   bool
	}{
		{http.StatusTooManyRequests, true},
		{http.StatusBadGateway, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusGatewayTimeout, true},
		{http.StatusOK, false},
		{http.StatusFound, false},
		{http.StatusForbidden, false},
		{http.StatusNotFound, false},
		{http.StatusInternalServerError, false},
		{http.StatusNotImplemented, false},
	} {
		if got := RetryableStatus(tc.status); got != tc.want {
			t.Errorf("RetryableStatus(%d) = %v, want %v", tc.status, got, tc.want)
		}
	}
}
