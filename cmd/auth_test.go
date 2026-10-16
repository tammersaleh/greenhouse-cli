package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/auth"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

func TestAuthLoginStdinStatusLogout(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)

	rows, stderr, err := run(t, f, "Cookie: cf_clearance=junk; _session_id=live-session; _ga=1", "auth", "login", "--stdin")
	if err != nil {
		t.Fatalf("login: %v %s", err, stderr)
	}
	row := rows[0]
	if row["logged_in"] != true || row["user_id"] != float64(testUserID) || row["auth_method"] != "stdin" || row["source"] != "file" || row["path"] != path || row["saved_at"] == "" {
		t.Fatalf("login row %v", row)
	}
	if row["user_name"] != testUserName || row["email"] != testUserEmail {
		t.Fatalf("login row identity %v", row)
	}
	if meta(t, rows)["has_more"] != false {
		t.Fatal("trailer")
	}
	req := f.last()
	if req.Path != "/dashboard" || req.Cookie != "_session_id=live-session" || req.XHR != "" || !strings.HasPrefix(req.UserAgent, "greenhouse-cli/") {
		t.Fatalf("validation request %+v", req)
	}

	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("credentials file: %v %v", st, err)
	}
	var saved auth.Credentials
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Host != f.srv.URL || saved.UserID != testUserID || saved.AuthMethod != "stdin" || len(saved.Cookies) != 1 || saved.Cookies[auth.SessionCookie] != "live-session" {
		t.Fatalf("saved %+v", saved)
	}
	if strings.Contains(string(raw), testUserName) || strings.Contains(string(raw), testUserEmail) {
		t.Fatalf("name and email must not be persisted: %s", raw)
	}

	// logged_in must be the first key.
	var cli CLI
	var out strings.Builder
	cli.SetOutput(&out, &strings.Builder{})
	cli.SetInput(strings.NewReader("_session_id=live-session"))
	cli.APIURL = f.srv.URL
	if err := (&AuthLoginCmd{Stdin: true}).Run(&cli); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), `{"logged_in":true,`) {
		t.Fatalf("login output %q", out.String())
	}

	// Status validates over the network and reports the stored identity.
	before := f.count("/dashboard")
	rows, _, err = run(t, f, "", "auth", "status")
	if err != nil {
		t.Fatal(err)
	}
	row = rows[0]
	if _, ok := row["logged_in"]; ok {
		t.Fatalf("status must not carry logged_in: %v", row)
	}
	if row["user_id"] != float64(testUserID) || row["auth_method"] != "stdin" || row["source"] != "file" || row["path"] != path || row["saved_at"] == "" {
		t.Fatalf("status %v", row)
	}
	if row["user_name"] != testUserName || row["email"] != testUserEmail {
		t.Fatalf("status identity %v", row)
	}
	if f.count("/dashboard") != before+1 {
		t.Fatal("status must validate over the network")
	}
	meta(t, rows)

	// Logout deletes the file.
	rows, _, err = run(t, f, "", "auth", "logout")
	if err != nil || rows[0]["logged_out"] != true || rows[0]["path"] != path {
		t.Fatalf("logout %v %v", rows, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("file still present after logout")
	}
	if rows, _, err := run(t, f, "", "auth", "logout"); err != nil || rows[0]["logged_out"] != true {
		t.Fatalf("second logout must succeed: %v %v", rows, err)
	}

	// Status with nothing stored is not_authed without a network call.
	before = f.count("/dashboard")
	_, _, err = run(t, f, "", "auth", "status")
	oErr := wantExit(t, err, output.ExitAuth, "not_authed")
	if !strings.Contains(oErr.Hint, "greenhouse auth login --chrome") {
		t.Fatalf("hint %q", oErr.Hint)
	}
	if f.count("/dashboard") != before {
		t.Fatal("no network call without credentials")
	}
}

func TestAuthLoginFlags(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)

	_, _, err := run(t, f, "", "auth", "login")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
	_, _, err = run(t, f, "", "auth", "login", "--stdin", "--chrome")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")
	_, _, err = run(t, f, "", "auth", "login", "--stdin", "--profile", "Default")
	wantExit(t, err, output.ExitGeneral, "invalid_flags")

	_, _, err = run(t, f, "cf_clearance=junk", "auth", "login", "--stdin")
	oErr := wantExit(t, err, output.ExitAuth, "missing_session_cookie")
	if !strings.Contains(oErr.Detail, auth.SessionCookie) {
		t.Fatalf("detail %q", oErr.Detail)
	}
	if len(f.requests) != 0 {
		t.Fatal("no network call without a session cookie")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("nothing must be saved")
	}
}

func TestAuthLoginDeadSession(t *testing.T) {
	t.Run("sign-in redirect", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		_, _, err := run(t, f, "_session_id=stale", "auth", "login", "--stdin")
		oErr := wantExit(t, err, output.ExitAuth, "not_authed")
		if !strings.Contains(oErr.Hint, "greenhouse auth login --chrome") {
			t.Fatalf("hint %q", oErr.Hint)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("rejected session must not be saved")
		}
	})
	t.Run("401", func(t *testing.T) {
		isolate(t)
		f := newFakeGreenhouse(t)
		f.handle("/dashboard", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
		_, _, err := run(t, f, "_session_id=live-session", "auth", "login", "--stdin")
		wantExit(t, err, output.ExitAuth, "not_authed")
	})
	t.Run("stored session died", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "stale")
		_, _, err := run(t, f, "", "auth", "status")
		wantExit(t, err, output.ExitAuth, "not_authed")
	})
}

func TestStoredHostMustMatchAPIURL(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	if err := auth.Save(path, &auth.Credentials{Host: "https://other.example.test", Cookies: map[string]string{auth.SessionCookie: "live-session"}}); err != nil {
		t.Fatal(err)
	}
	_, _, err := run(t, f, "", "auth", "status")
	oErr := wantExit(t, err, output.ExitAuth, "not_authed")
	if !strings.Contains(oErr.Detail, "other.example.test") {
		t.Fatalf("detail %q", oErr.Detail)
	}
	if len(f.requests) != 0 {
		t.Fatal("the cookie must not be sent to a different host")
	}

	// Only case and a trailing slash may differ.
	if err := auth.Save(path, &auth.Credentials{Host: strings.ToUpper(f.srv.URL) + "/", Cookies: map[string]string{auth.SessionCookie: "live-session"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, f, "", "auth", "status"); err != nil {
		t.Fatalf("normalized host must match: %v", err)
	}
}

// TestAuthStatusWithoutIdentityKeys: only Greenhouse.userId is required;
// a dashboard without the ZendeskConfig keys reports null name and email.
func TestAuthStatusWithoutIdentityKeys(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	f.noIdentity = true
	loggedIn(t, f, path, "live-session")
	rows, _, err := run(t, f, "", "auth", "status")
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	name, hasName := row["user_name"]
	email, hasEmail := row["email"]
	if row["user_id"] != float64(testUserID) || !hasName || name != nil || !hasEmail || email != nil {
		t.Fatalf("status %v", row)
	}
}

func TestEnvCookieOverridesFile(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "stale")
	t.Setenv(auth.EnvCookie, "cf_clearance=junk; _session_id=live-session")

	rows, _, err := run(t, f, "", "auth", "status")
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if row["source"] != "env" || row["auth_method"] != "env" || row["user_id"] != float64(testUserID) {
		t.Fatalf("status %v", row)
	}
	if _, ok := row["path"]; ok {
		t.Fatalf("env source must not report a path: %v", row)
	}
	if f.last().Cookie != "_session_id=live-session" {
		t.Fatalf("cookie %q", f.last().Cookie)
	}

	t.Setenv(auth.EnvCookie, "cf_clearance=junk")
	_, _, err = run(t, f, "", "auth", "status")
	wantExit(t, err, output.ExitAuth, "not_authed")
}

func TestForbidden(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	f.handle("/dashboard", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	_, _, err := run(t, f, "", "auth", "status")
	oErr := wantExit(t, err, output.ExitGeneral, "forbidden")
	if oErr.Endpoint != "/dashboard" {
		t.Fatalf("endpoint %q", oErr.Endpoint)
	}
	if f.count("/dashboard") != 1 {
		t.Fatal("403 must not retry")
	}
}

func TestRetries(t *testing.T) {
	t.Run("429 then success", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		n := 0
		f.handle("/dashboard", func(w http.ResponseWriter, r *http.Request) {
			n++
			if n == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			f.dashboard(w, r)
		})
		rows, _, err := run(t, f, "", "auth", "status")
		if err != nil || rows[0]["user_id"] != float64(testUserID) {
			t.Fatalf("%v %v", rows, err)
		}
		if n != 2 {
			t.Fatalf("%d attempts", n)
		}
	})
	t.Run("429 exhausted is exit 3", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		f.handle("/dashboard", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
		_, _, err := run(t, f, "", "auth", "status")
		oErr := wantExit(t, err, output.ExitRateLimit, "rate_limited")
		if oErr.Endpoint != "/dashboard" || oErr.Hint == "" {
			t.Fatalf("%+v", oErr)
		}
		if f.count("/dashboard") != 3 {
			t.Fatalf("%d attempts, want the retry budget", f.count("/dashboard"))
		}
	})
	t.Run("cloudflare challenge then success", func(t *testing.T) {
		path := isolate(t)
		f := newFakeGreenhouse(t)
		loggedIn(t, f, path, "live-session")
		n := 0
		f.handle("/dashboard", func(w http.ResponseWriter, r *http.Request) {
			n++
			if n == 1 {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title></head><body></body></html>`))
				return
			}
			f.dashboard(w, r)
		})
		rows, _, err := run(t, f, "", "auth", "status")
		if err != nil || rows[0]["user_id"] != float64(testUserID) {
			t.Fatalf("%v %v", rows, err)
		}
		if n != 2 {
			t.Fatalf("%d attempts", n)
		}
	})
}

func TestTraceCarriesNoCookie(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	n := 0
	f.handle("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		f.dashboard(w, r)
	})
	_, stderr, err := run(t, f, "", "--trace", "auth", "status")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr, "live-session") || strings.Contains(stderr, "_session_id") {
		t.Fatalf("trace leaks the cookie: %s", stderr)
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 2 {
		t.Fatalf("want one event per attempt: %s", stderr)
	}
	for _, want := range []string{`"kind":"http"`, `"method":"GET"`, `"path":"/dashboard"`, `"status":502`, `"attempt":1`, `"latency_ms"`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("event lacks %s: %s", want, lines[0])
		}
	}
	if !strings.Contains(lines[1], `"status":200`) || !strings.Contains(lines[1], `"attempt":2`) {
		t.Errorf("second event %s", lines[1])
	}
}

func TestAuthLoginChrome(t *testing.T) {
	path := isolate(t)
	f := newFakeGreenhouse(t)
	t.Setenv(auth.EnvChromePassword, "unused-for-plaintext-cookies")
	host := hostOf(f.srv.URL)
	writeChromeProfile(t, "Default", host, "stale")
	writeChromeProfile(t, "Profile 1", host, "live-session")
	writeChromeProfile(t, "Profile 2", "app5.greenhouse.io", "other-tenant")

	// Without --profile every candidate is validated; the first live one wins.
	rows, _, err := run(t, f, "", "auth", "login", "--chrome")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["logged_in"] != true || rows[0]["auth_method"] != "chrome:Profile 1" || rows[0]["user_id"] != float64(testUserID) {
		t.Fatalf("row %v", rows[0])
	}
	var cookies []string
	for _, r := range f.requests {
		cookies = append(cookies, r.Cookie)
	}
	if strings.Join(cookies, ",") != "_session_id=stale,_session_id=live-session" {
		t.Fatalf("validation order %v", cookies)
	}
	saved, err := auth.Load(path)
	if err != nil || saved.SessionID() != "live-session" || saved.AuthMethod != "chrome:Profile 1" {
		t.Fatalf("saved %+v %v", saved, err)
	}

	// --profile pins one and reports its death.
	_, _, err = run(t, f, "", "auth", "login", "--chrome", "--profile", "Default")
	wantExit(t, err, output.ExitAuth, "not_authed")

	// No profile holds a session for this host.
	f.handle("/dashboard", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/users/sign_in", http.StatusFound) })
	_, _, err = run(t, f, "", "auth", "login", "--chrome")
	oErr := wantExit(t, err, output.ExitAuth, "not_authed")
	if !strings.Contains(oErr.Detail, "Default") || !strings.Contains(oErr.Detail, "Profile 1") {
		t.Fatalf("detail should name the profiles tried: %q", oErr.Detail)
	}
}

func TestAuthLoginChromeUndecryptable(t *testing.T) {
	isolate(t)
	f := newFakeGreenhouse(t)
	t.Setenv(auth.EnvChromePassword, "wrong")
	writeUndecryptableChromeProfile(t, "Default", hostOf(f.srv.URL))
	_, _, err := run(t, f, "", "auth", "login", "--chrome")
	oErr := wantExit(t, err, output.ExitAuth, "chrome_auth_failed")
	if !strings.Contains(oErr.Hint, auth.EnvChromePassword) || strings.Contains(oErr.Hint, "Sign in") {
		t.Fatalf("hint must point at the keychain password, not at signing in: %q", oErr.Hint)
	}
	if !strings.Contains(oErr.Detail, "Default") {
		t.Fatalf("detail %q", oErr.Detail)
	}
	if len(f.requests) != 0 {
		t.Fatal("no network call without a decrypted session")
	}
}

func TestAuthLoginChromeNoSession(t *testing.T) {
	isolate(t)
	f := newFakeGreenhouse(t)
	t.Setenv(auth.EnvChromePassword, "x")
	writeChromeProfile(t, "Default", "app5.greenhouse.io", "other-tenant")
	_, _, err := run(t, f, "", "auth", "login", "--chrome")
	oErr := wantExit(t, err, output.ExitAuth, "chrome_auth_failed")
	if !strings.Contains(oErr.Hint, "Sign in to Greenhouse in Chrome") || strings.Contains(oErr.Hint, auth.EnvChromePassword) {
		t.Fatalf("hint %q", oErr.Hint)
	}
	if len(f.requests) != 0 {
		t.Fatal("no network call without a candidate session")
	}
}
