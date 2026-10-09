package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCookieHeader(t *testing.T) {
	tests := []struct {
		in   string
		want map[string]string
	}{
		{"a=1; b=2", map[string]string{"a": "1", "b": "2"}},
		{"Cookie: _session_id=x; junk; =bad", map[string]string{"_session_id": "x"}},
		{" _session_id = spaced ", map[string]string{"_session_id": "spaced"}},
		{"", map[string]string{}},
	}
	for _, tt := range tests {
		got := ParseCookieHeader(tt.in)
		if len(got) != len(tt.want) {
			t.Fatalf("%q: got %v want %v", tt.in, got, tt.want)
		}
		for k, v := range tt.want {
			if got[k] != v {
				t.Errorf("%q: %s=%q want %q", tt.in, k, got[k], v)
			}
		}
	}
}

func TestSessionFromHeader(t *testing.T) {
	if got := SessionFromHeader("cf_clearance=junk; _session_id=abc; _ga=1"); got != "abc" {
		t.Fatalf("got %q", got)
	}
	if got := SessionFromHeader("cf_clearance=junk"); got != "" {
		t.Fatalf("got %q want empty", got)
	}
}

func TestSaveLoadResolveDelete(t *testing.T) {
	t.Setenv(EnvCookie, "")
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "credentials.json")

	if _, _, err := Resolve(path); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("missing file: got %v", err)
	}

	c := &Credentials{Host: "https://x", Cookies: map[string]string{SessionCookie: "t"}, UserID: 42, AuthMethod: "chrome:Default"}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", st.Mode().Perm())
	}
	// Re-saving over a file with a loose mode tightens it.
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("perm after re-save %v", st.Mode().Perm())
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "sub", ".credentials-*")); len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
	raw, _ := os.ReadFile(path)
	for _, key := range []string{`"host"`, `"cookies"`, `"_session_id"`, `"user_id": 42`, `"auth_method"`, `"saved_at"`} {
		if !bytes.Contains(raw, []byte(key)) {
			t.Errorf("file lacks %s: %s", key, raw)
		}
	}
	got, src, err := Resolve(path)
	if err != nil || src != SourceFile || got.UserID != 42 || got.SessionID() != "t" || got.SavedAt == "" {
		t.Fatalf("got %+v %v %v", got, src, err)
	}

	// A file without the session cookie is not a login.
	if err := Save(path, &Credentials{Cookies: map[string]string{"other": "x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("file without session: %v", err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("corrupt file: %v", err)
	}

	if err := Delete(path); err != nil {
		t.Fatal(err)
	}
	if err := Delete(path); err != nil {
		t.Fatal("second delete must be a no-op")
	}
}

func TestResolveEnvOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")
	if err := Save(path, &Credentials{Cookies: map[string]string{SessionCookie: "file"}, UserID: 1}); err != nil {
		t.Fatal(err)
	}

	t.Setenv(EnvCookie, "cf_clearance=junk; _session_id=env; _ga=1")
	got, src, err := Resolve(path)
	if err != nil || src != SourceEnv || got.SessionID() != "env" || got.UserID != 0 || got.AuthMethod != "env" {
		t.Fatalf("env override: %+v %v %v", got, src, err)
	}
	if len(got.Cookies) != 1 {
		t.Fatalf("env jar must keep only %s: %v", SessionCookie, got.Cookies)
	}

	t.Setenv(EnvCookie, "cf_clearance=junk")
	if _, _, err := Resolve(path); err == nil {
		t.Fatal("env without session cookie must error")
	}
	t.Setenv(EnvCookie, "   ")
	if got, _, err := Resolve(path); err != nil || got.SessionID() != "file" {
		t.Fatalf("blank env must fall through to file: %v %v", got, err)
	}
}

// encrypt mirrors Chrome's v10 scheme so the test DB is realistic.
func encrypt(t *testing.T, key []byte, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(out, padded)
	return append([]byte("v10"), out...)
}

func writeCookiesDB(t *testing.T, path string, rows [][]any) {
	t.Helper()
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
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO cookies VALUES (?,?,?,?,?)`, r...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChromeSessions(t *testing.T) {
	t.Setenv(EnvChromePassword, "")
	password := "test-password"
	key, err := pbkdf2.Key(sha1.New, password, []byte("saltysalt"), 1003, 16)
	if err != nil {
		t.Fatal(err)
	}
	const host = "app6.greenhouse.io"
	hostHash := sha256.Sum256([]byte(host))

	dir := t.TempDir()
	// Profile 1: a session with the Chrome 130+ host-hash prefix, plus noise.
	writeCookiesDB(t, filepath.Join(dir, "Profile 1", "Cookies"), [][]any{
		{host, "_session_id", "", encrypt(t, key, append(hostHash[:], []byte("sess-one")...)), 0},
		{".greenhouse.io", "cf_clearance", "", encrypt(t, key, []byte("cf")), 0},
		{host, "_ga", "plain", []byte{}, 0},
		{"example.com", "_session_id", "", encrypt(t, key, []byte("other-site")), 0},
	})
	// Default: a second session for the same host, no prefix.
	writeCookiesDB(t, filepath.Join(dir, "Default", "Cookies"), [][]any{
		{host, "_session_id", "", encrypt(t, key, []byte("sess-default")), 0},
	})
	// Profile 2: a different Greenhouse host must not match.
	writeCookiesDB(t, filepath.Join(dir, "Profile 2", "Cookies"), [][]any{
		{"app5.greenhouse.io", "_session_id", "", encrypt(t, key, []byte("wrong-host")), 0},
	})
	// Not a profile directory.
	writeCookiesDB(t, filepath.Join(dir, "System Profile", "Cookies"), [][]any{
		{host, "_session_id", "", encrypt(t, key, []byte("system")), 0},
	})

	sessions, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].Profile != "Default" || sessions[0].SessionID != "sess-default" ||
		sessions[1].Profile != "Profile 1" || sessions[1].SessionID != "sess-one" {
		t.Fatalf("sessions %+v", sessions)
	}

	only, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host, Password: password, Profile: "Profile 1"})
	if err != nil || len(only) != 1 || only[0].SessionID != "sess-one" {
		t.Fatalf("explicit profile: %+v %v", only, err)
	}
	if _, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host, Password: password, Profile: "Profile 2"}); !errors.Is(err, ErrNoChromeSession) {
		t.Fatalf("explicit profile without session: %v", err)
	}
	if _, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host, Password: password, Profile: "Nope"}); err == nil || errors.Is(err, ErrNoChromeSession) {
		t.Fatalf("explicit missing profile must be a read error: %v", err)
	}
	if _, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: "nowhere.test", Password: password}); !errors.Is(err, ErrNoChromeSession) {
		t.Fatalf("no session: %v", err)
	}
	if _, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host, Password: "wrong"}); !errors.Is(err, ErrChromeRead) || !strings.Contains(err.Error(), "Profile 1") {
		t.Fatalf("wrong password must be a read failure naming the profile, not a missing session: %v", err)
	}
	if _, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host, Password: "wrong", Profile: "Default"}); err == nil || errors.Is(err, ErrNoChromeSession) {
		t.Fatalf("wrong password with --profile: %v", err)
	}
	if _, err := ChromeSessions(ChromeOptions{UserDataDir: filepath.Join(dir, "missing"), Host: host, Password: password}); err == nil {
		t.Fatal("missing user data dir must error")
	}

	t.Setenv(EnvChromePassword, password)
	fromEnv, err := ChromeSessions(ChromeOptions{UserDataDir: dir, Host: host})
	if err != nil || len(fromEnv) != 2 {
		t.Fatalf("password from env: %+v %v", fromEnv, err)
	}
}
