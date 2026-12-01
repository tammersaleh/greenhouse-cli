package cmd

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/auth"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// testUserID is the synthetic Greenhouse.userId the fake dashboard serves;
// testUserName and testUserEmail are its ZendeskConfig.userName and
// ZendeskConfig.userEmail.
const (
	testUserID    int64 = 4321709006
	testUserName        = "Alice Adams"
	testUserEmail       = "alice@example.com"
)

// testNow is the clock every run sees.
var testNow = time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)

// seenRequest is what the fake server saw.
type seenRequest struct {
	Method    string
	Path      string
	Query     url.Values
	Cookie    string
	Accept    string
	XHR       string
	UserAgent string
	// POST fields; empty on a GET. Form is the decoded body of a
	// form-encoded POST, nil otherwise.
	ContentType string
	CSRFToken   string
	Body        string
	Form        url.Values
}

// fakeGreenhouse is an httptest server dispatching on path. sessions maps
// a live _session_id to the user id its dashboard reports; any other cookie
// gets the Devise sign-in redirect.
type fakeGreenhouse struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests []seenRequest
	sessions map[string]int64
	// noIdentity drops the ZendeskConfig name and email from the dashboard.
	noIdentity bool
}

func newFakeGreenhouse(t *testing.T) *fakeGreenhouse {
	t.Helper()
	return newFake(t, false)
}

// newFakeGreenhouseTLS is the fake over TLS, for commands that only speak
// https (presigned downloads). run trusts its certificate.
func newFakeGreenhouseTLS(t *testing.T) *fakeGreenhouse {
	t.Helper()
	return newFake(t, true)
}

func newFake(t *testing.T, tls bool) *fakeGreenhouse {
	t.Helper()
	f := &fakeGreenhouse{t: t, handlers: map[string]http.HandlerFunc{}, sessions: map[string]int64{"live-session": testUserID}}
	start := httptest.NewServer
	if tls {
		start = httptest.NewTLSServer
	}
	f.srv = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		var form url.Values
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			form, _ = url.ParseQuery(string(body))
		}
		f.mu.Lock()
		f.requests = append(f.requests, seenRequest{
			Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(),
			Cookie: r.Header.Get("Cookie"), Accept: r.Header.Get("Accept"),
			XHR: r.Header.Get("X-Requested-With"), UserAgent: r.Header.Get("User-Agent"),
			ContentType: r.Header.Get("Content-Type"), CSRFToken: r.Header.Get("X-CSRF-Token"),
			Body: string(body), Form: form,
		})
		h, ok := f.handlers[r.URL.Path]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	f.handlers["/dashboard"] = f.dashboard
	return f
}

// handle replaces the handler for path.
func (f *fakeGreenhouse) handle(path string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[path] = h
}

// sessionOf reads _session_id from the request's Cookie header.
func sessionOf(r *http.Request) string {
	c, err := r.Cookie(auth.SessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// testCSRFToken is the csrf-token meta the fake dashboard carries.
const testCSRFToken = "synthetic-csrf-token"

// dashboard serves the js-metadata page (with the csrf-token meta) for a
// live session and the sign-in redirect otherwise, like Devise.
func (f *fakeGreenhouse) dashboard(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	uid, ok := f.sessions[sessionOf(r)]
	f.mu.Unlock()
	if !ok {
		http.Redirect(w, r, "/users/sign_in", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	identity := ""
	if !f.noIdentity {
		identity = fmt.Sprintf(`<script class="js-metadata" data-key="ZendeskConfig.userName" data-value="%s"></script>
<script class="js-metadata" data-key="ZendeskConfig.userEmail" data-value="%s"></script>
`, testUserName, testUserEmail)
	}
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><title>Dashboard</title>
<meta name="csrf-param" content="authenticity_token" />
<meta name="csrf-token" content="%s" />
<script class="js-metadata" data-key="Greenhouse.userId" data-value="%d"></script>
%s</head><body><div id="app"></div></body></html>`, testCSRFToken, uid, identity)
}

func (f *fakeGreenhouse) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if r.Path == path {
			n++
		}
	}
	return n
}

// seen returns a copy of every request so far.
func (f *fakeGreenhouse) seen() []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seenRequest(nil), f.requests...)
}

func (f *fakeGreenhouse) last() seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		f.t.Fatal("no requests")
	}
	return f.requests[len(f.requests)-1]
}

// isolate clears every GREENHOUSE_* variable and points HOME and
// XDG_CONFIG_HOME at a temp dir so no test can read or write the real
// credentials file. It returns the credentials path under that dir.
func isolate(t *testing.T) string {
	t.Helper()
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GREENHOUSE_") {
			t.Setenv(k, "")
			_ = os.Unsetenv(k)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	path, err := auth.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, home) {
		t.Fatalf("credentials path %s escaped the temp HOME %s", path, home)
	}
	return path
}

// run executes argv against the fake with stdin as input, returning stdout
// rows, stderr, and the error kong's Run returned. Retries are instant.
func run(t *testing.T, f *fakeGreenhouse, stdin string, argv ...string) ([]map[string]any, string, error) {
	t.Helper()
	var cli CLI
	parser, err := kong.New(&cli, kong.Name("greenhouse"))
	if err != nil {
		t.Fatal(err)
	}
	kctx, err := parser.Parse(append([]string{"--api-url", f.srv.URL}, argv...))
	if err != nil {
		return nil, "", err
	}
	var out, errw bytes.Buffer
	cli.SetOutput(&out, &errw)
	cli.SetInput(strings.NewReader(stdin))
	cli.SetRetry(3, 0)
	cli.SetNow(func() time.Time { return testNow })
	if f.srv.TLS != nil {
		tr := f.srv.Client().Transport
		cli.SetHTTPClients(&http.Client{Transport: tr}, &http.Client{Transport: tr})
	}
	cli.SetChromeDir(filepath.Join(os.Getenv("HOME"), "chrome"))
	runErr := kctx.Run(&cli)
	var rows []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("non-JSON stdout line %q", line)
		}
		rows = append(rows, m)
	}
	return rows, errw.String(), runErr
}

// loggedIn writes a credentials file holding sessionID for the fake's host.
func loggedIn(t *testing.T, f *fakeGreenhouse, path, sessionID string) {
	t.Helper()
	c := &auth.Credentials{Host: f.srv.URL, Cookies: map[string]string{auth.SessionCookie: sessionID}, UserID: testUserID, AuthMethod: "test"}
	if err := auth.Save(path, c); err != nil {
		t.Fatal(err)
	}
}

// writeChromeProfile writes a plaintext Cookies database for one profile
// under the fake Chrome user data dir, holding _session_id for host.
func writeChromeProfile(t *testing.T, profile, host, sessionID string) {
	t.Helper()
	writeChromeCookie(t, profile, host, sessionID, []byte{})
}

// writeUndecryptableChromeProfile writes a profile whose _session_id is an
// encrypted blob no password can decrypt (not a whole AES block).
func writeUndecryptableChromeProfile(t *testing.T, profile, host string) {
	t.Helper()
	writeChromeCookie(t, profile, host, "", []byte("v10xxxxx"))
}

func writeChromeCookie(t *testing.T, profile, host, plain string, encrypted []byte) {
	t.Helper()
	path := filepath.Join(os.Getenv("HOME"), "chrome", profile, "Cookies")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE cookies (host_key TEXT, name TEXT, value TEXT, encrypted_value BLOB, expires_utc INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO cookies VALUES (?,?,?,?,?)`, host, auth.SessionCookie, plain, encrypted, 0); err != nil {
		t.Fatal(err)
	}
}

func meta(t *testing.T, rows []map[string]any) map[string]any {
	t.Helper()
	if len(rows) == 0 {
		t.Fatal("no output")
	}
	m, ok := rows[len(rows)-1]["_meta"].(map[string]any)
	if !ok {
		t.Fatalf("last line is not a trailer: %v", rows[len(rows)-1])
	}
	return m
}

func wantExit(t *testing.T, err error, code int, errCode string) *output.Error {
	t.Helper()
	var oErr *output.Error
	if errors.As(err, &oErr) {
		if oErr.Code != code || (errCode != "" && oErr.Err != errCode) {
			t.Fatalf("got %+v, want exit %d %s", oErr, code, errCode)
		}
		return oErr
	}
	var exitErr *output.ExitError
	if errors.As(err, &exitErr) {
		if exitErr.Code != code {
			t.Fatalf("exit %d want %d", exitErr.Code, code)
		}
		return nil
	}
	t.Fatalf("got %v, want exit %d", err, code)
	return nil
}
