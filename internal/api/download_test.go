package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// presignedQuery stands in for what S3 puts on a presigned URL: the
// signature and the candidate's file name. Neither may ever be printed.
const presignedQuery = "?X-Amz-Signature=FAKESIG123&response-content-disposition=attachment%3B%20filename%3D%22secret-name.pdf%22"

// tlsFake is a TLS server recording requests, serving scripted responses
// in order (the last repeats).
type tlsFake struct {
	srv       *httptest.Server
	mu        sync.Mutex
	requests  []seen
	responses []http.HandlerFunc
}

func newTLSFake(t *testing.T, responses ...http.HandlerFunc) *tlsFake {
	t.Helper()
	f := &tlsFake{responses: responses}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, seen{Method: r.Method, URI: r.URL.RequestURI(), Header: r.Header.Clone()})
		n := len(f.requests) - 1
		f.mu.Unlock()
		if n >= len(f.responses) {
			n = len(f.responses) - 1
		}
		f.responses[n](w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *tlsFake) seen() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seen(nil), f.requests...)
}

// downloadClient is a Client whose Greenhouse host and download transport
// both point at f, with the session cookie set, so a leak would show up.
func downloadClient(f *tlsFake, opts ...Option) *Client {
	opts = append([]Option{
		WithRetry(3, 0), WithVersion("1.2.3"),
		WithHTTPClient(&http.Client{Transport: f.srv.Client().Transport}),
		WithDownloadClient(&http.Client{Transport: f.srv.Client().Transport}),
	}, opts...)
	return New(f.srv.URL, "secret-session", opts...)
}

func body(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, s) }
}

func statusOnly(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func TestDownloadSendsNoSessionAndNoXHRHeaders(t *testing.T) {
	f := newTLSFake(t, body("hello"))
	c := downloadClient(f)
	var dst bytes.Buffer
	n, err := c.Download(context.Background(), f.srv.URL+"/bucket/key"+presignedQuery, &dst)
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 || dst.String() != "hello" {
		t.Fatalf("got %d bytes %q", n, dst.String())
	}
	reqs := f.seen()
	if len(reqs) != 1 {
		t.Fatalf("%d requests, want 1", len(reqs))
	}
	r := reqs[0]
	if r.Method != http.MethodGet {
		t.Errorf("method %s", r.Method)
	}
	if r.URI != "/bucket/key"+presignedQuery {
		t.Errorf("request URI %q lost the presigned query", r.URI)
	}
	for _, h := range []string{"Cookie", "X-CSRF-Token", "X-Requested-With"} {
		if v := r.Header.Get(h); v != "" {
			t.Errorf("%s header sent to the presigned host: %q", h, v)
		}
	}
	if ua := r.Header.Get("User-Agent"); ua != "greenhouse-cli/1.2.3" {
		t.Errorf("User-Agent %q", ua)
	}
}

func TestDownloadRejectsNonHTTPSAndRelativeURLs(t *testing.T) {
	f := newTLSFake(t, body("x"))
	c := downloadClient(f)
	for _, raw := range []string{"", "/bucket/key", "http://files.example.com/key", "files.example.com/key", "ftp://files.example.com/key", "https://", "://bad"} {
		var dst bytes.Buffer
		_, err := c.Download(context.Background(), raw, &dst)
		var de *DownloadError
		if !errors.As(err, &de) || de.Status != 0 {
			t.Errorf("%q: got %v, want DownloadError without status", raw, err)
		}
		if dst.Len() != 0 {
			t.Errorf("%q: wrote %d bytes", raw, dst.Len())
		}
	}
	if len(f.seen()) != 0 {
		t.Fatalf("%d requests sent for rejected URLs", len(f.seen()))
	}
}

func TestDownloadDoesNotFollowRedirects(t *testing.T) {
	f := newTLSFake(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	c := downloadClient(f)
	var dst bytes.Buffer
	_, err := c.Download(context.Background(), f.srv.URL+"/key"+presignedQuery, &dst)
	var de *DownloadError
	if !errors.As(err, &de) || de.Status != http.StatusFound {
		t.Fatalf("got %v, want DownloadError 302", err)
	}
	if len(f.seen()) != 1 {
		t.Fatalf("%d requests, want 1 (redirect followed)", len(f.seen()))
	}
	if dst.Len() != 0 {
		t.Fatalf("redirect body written: %q", dst.String())
	}
}

func TestDownloadRetryPolicy(t *testing.T) {
	tests := []struct {
		name       string
		responses  []http.HandlerFunc
		wantStatus int // 0 means success
		wantReqs   int
	}{
		{"503 then 200", []http.HandlerFunc{statusOnly(503), body("ok")}, 0, 2},
		{"500 then 200", []http.HandlerFunc{statusOnly(500), body("ok")}, 0, 2},
		{"429 then 200", []http.HandlerFunc{statusOnly(429), body("ok")}, 0, 2},
		{"502 504 then 200", []http.HandlerFunc{statusOnly(502), statusOnly(504), body("ok")}, 0, 3},
		{"503 exhausts the budget", []http.HandlerFunc{statusOnly(503)}, 503, 3},
		{"404 is final", []http.HandlerFunc{statusOnly(404), body("ok")}, 404, 1},
		{"403 is final", []http.HandlerFunc{statusOnly(403), body("ok")}, 403, 1},
		{"400 is final", []http.HandlerFunc{statusOnly(400), body("ok")}, 400, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTLSFake(t, tt.responses...)
			c := downloadClient(f)
			var dst bytes.Buffer
			_, err := c.Download(context.Background(), f.srv.URL+"/key"+presignedQuery, &dst)
			if tt.wantStatus == 0 {
				if err != nil || dst.String() != "ok" {
					t.Fatalf("got %v %q, want ok", err, dst.String())
				}
			} else {
				var de *DownloadError
				if !errors.As(err, &de) || de.Status != tt.wantStatus {
					t.Fatalf("got %v, want DownloadError %d", err, tt.wantStatus)
				}
				if dst.Len() != 0 {
					t.Fatalf("error body written: %q", dst.String())
				}
			}
			if got := len(f.seen()); got != tt.wantReqs {
				t.Fatalf("%d requests, want %d", got, tt.wantReqs)
			}
			for _, r := range f.seen() {
				if r.URI != "/key"+presignedQuery {
					t.Errorf("retry hit %q, not the same URL", r.URI)
				}
			}
		})
	}
}

func TestDownloadMidBodyErrorIsFinalAndSanitized(t *testing.T) {
	f := newTLSFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "partial")
	})
	c := downloadClient(f)
	var dst bytes.Buffer
	_, err := c.Download(context.Background(), f.srv.URL+"/key"+presignedQuery, &dst)
	var de *DownloadError
	if !errors.As(err, &de) || de.Status != 0 || de.Cause == "" {
		t.Fatalf("got %v, want DownloadError with a cause", err)
	}
	if strings.Contains(err.Error(), "FAKESIG123") || strings.Contains(err.Error(), "secret-name") {
		t.Fatalf("error leaks the presigned query: %v", err)
	}
	if len(f.seen()) != 1 {
		t.Fatalf("%d requests, want 1: a copy failure must not retry", len(f.seen()))
	}
}

func TestDownloadTransportErrorNeverCarriesTheURL(t *testing.T) {
	// A server that is already closed refuses the connection.
	closed := httptest.NewTLSServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	f := newTLSFake(t, body("x"))
	c := downloadClient(f)

	var buf bytes.Buffer
	ctx := WithTracer(context.Background(), NewJSONLinesTracer(&buf))
	var dst bytes.Buffer
	_, err := c.Download(ctx, closedURL+"/key"+presignedQuery, &dst)
	var de *DownloadError
	if !errors.As(err, &de) || de.Status != 0 {
		t.Fatalf("got %v, want DownloadError", err)
	}
	for _, bad := range []string{"FAKESIG123", "secret-name", "/key"} {
		if strings.Contains(err.Error(), bad) {
			t.Errorf("error leaks %q: %v", bad, err)
		}
		if bad != "/key" && strings.Contains(buf.String(), bad) {
			t.Errorf("trace leaks %q: %s", bad, buf.String())
		}
	}
	if !strings.Contains(buf.String(), `"kind":"download"`) || !strings.Contains(buf.String(), `"error":"`) {
		t.Fatalf("trace lacks the download event with an error: %s", buf.String())
	}
}

func TestDownloadTraceCarriesHostAndPathOnly(t *testing.T) {
	f := newTLSFake(t, statusOnly(503), body("ok"))
	c := downloadClient(f)
	var buf bytes.Buffer
	ctx := WithTracer(context.Background(), NewJSONLinesTracer(&buf))
	var dst bytes.Buffer
	if _, err := c.Download(ctx, f.srv.URL+"/bucket/some%20key"+presignedQuery, &dst); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d trace lines, want 2: %s", len(lines), buf.String())
	}
	for i, line := range lines {
		for _, bad := range []string{"FAKESIG123", "secret-name", "X-Amz", "response-content", "?"} {
			if strings.Contains(line, bad) {
				t.Errorf("trace line %d leaks %q: %s", i, bad, line)
			}
		}
		for _, want := range []string{`"kind":"download"`, `"method":"GET"`, `"scheme":"https"`, `"host":"`, `"path":"/bucket/some%20key"`} {
			if !strings.Contains(line, want) {
				t.Errorf("trace line %d lacks %s: %s", i, want, line)
			}
		}
	}
	if !strings.Contains(lines[0], `"status":503`) || !strings.Contains(lines[0], `"attempt":1`) {
		t.Errorf("first line: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"status":200`) || !strings.Contains(lines[1], `"attempt":2`) || !strings.Contains(lines[1], `"bytes":2`) {
		t.Errorf("second line: %s", lines[1])
	}
}

func TestDownloadReturnsContextErrorAsIs(t *testing.T) {
	f := newTLSFake(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	c := downloadClient(f)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var dst bytes.Buffer
	_, err := c.Download(ctx, f.srv.URL+"/key"+presignedQuery, &dst)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want context.DeadlineExceeded", err)
	}
	if strings.Contains(err.Error(), "FAKESIG123") {
		t.Fatalf("error leaks the query: %v", err)
	}
}

func TestDownloadClientIsSeparateFromTheSession(t *testing.T) {
	// Whatever is passed in, New strips the jar and disables redirects, and
	// the Greenhouse client is a different object.
	jar := &recordingJar{}
	c := New("https://x", "s", WithDownloadClient(&http.Client{Jar: jar}))
	if c.download == c.http {
		t.Fatal("download client is the session client")
	}
	if c.download.Jar != nil {
		t.Fatal("download client kept a cookie jar")
	}
	if c.download.CheckRedirect == nil || c.download.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("download client follows redirects")
	}
	d := New("https://x", "s")
	if d.download == nil || d.download == d.http {
		t.Fatal("default download client missing or shared")
	}
}

type recordingJar struct{ http.CookieJar }

func TestSanitizeTransportError(t *testing.T) {
	inner := errors.New("connection refused")
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"plain", inner, "connection refused"},
		{"url.Error drops the URL", &url.Error{Op: "Get", URL: "https://h/k?X-Amz-Signature=FAKESIG123", Err: inner}, "connection refused"},
		{"net.OpError keeps the operation", &url.Error{Op: "Get", URL: "https://h/k?X-Amz-Signature=FAKESIG123", Err: &net.OpError{Op: "dial", Net: "tcp", Err: inner}}, "dial: connection refused"},
		{"download error", &DownloadError{Status: 503}, "HTTP 503"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizeTransportError(tt.err); got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}
