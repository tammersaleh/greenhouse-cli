// Package auth stores the Greenhouse browser session the CLI reuses: the
// _session_id cookie plus the identity it was validated against.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// EnvCookie is a raw Cookie header value that overrides the stored file.
// Only _session_id is kept from it.
const EnvCookie = "GREENHOUSE_COOKIE"

// SessionCookie is the one cookie Greenhouse authenticates with.
const SessionCookie = "_session_id"

// Credentials is the on-disk shape.
type Credentials struct {
	Host       string            `json:"host"`
	Cookies    map[string]string `json:"cookies"`
	UserID     int64             `json:"user_id"`
	AuthMethod string            `json:"auth_method"`
	SavedAt    string            `json:"saved_at"`
}

// SessionID returns the session cookie value, empty when absent.
func (c *Credentials) SessionID() string { return c.Cookies[SessionCookie] }

// Source says where Resolve found the session.
type Source string

const (
	SourceEnv  Source = "env"
	SourceFile Source = "file"
)

// DefaultPath is os.UserConfigDir()/greenhouse-cli/credentials.json.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine config directory: %w", err)
	}
	return filepath.Join(dir, "greenhouse-cli", "credentials.json"), nil
}

// ErrNotLoggedIn means no file (or one without a session) and no env override.
var ErrNotLoggedIn = errors.New("no credentials found; run 'greenhouse auth login --chrome'")

// Load reads path. A missing file or one without _session_id is
// ErrNotLoggedIn.
func Load(path string) (*Credentials, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotLoggedIn
		}
		return nil, err
	}
	var c Credentials
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if c.SessionID() == "" {
		return nil, ErrNotLoggedIn
	}
	return &c, nil
}

// Save writes path atomically with mode 0600 (also when the file already
// exists with a looser mode), creating the directory, and stamps SavedAt.
func Save(path string, c *Credentials) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c.SavedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".credentials-*.json")
	if err != nil {
		return err
	}
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Delete removes path; a missing file is not an error.
func Delete(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Resolve returns the session to use: GREENHOUSE_COOKIE when set, else the
// file. The env form carries no identity, so UserID is zero and callers
// learn it from the validation request.
func Resolve(path string) (*Credentials, Source, error) {
	if raw := os.Getenv(EnvCookie); strings.TrimSpace(raw) != "" {
		sid := SessionFromHeader(raw)
		if sid == "" {
			return nil, SourceEnv, fmt.Errorf("%s is set but holds no %s cookie", EnvCookie, SessionCookie)
		}
		return &Credentials{Cookies: map[string]string{SessionCookie: sid}, AuthMethod: "env"}, SourceEnv, nil
	}
	c, err := Load(path)
	if err != nil {
		return nil, SourceFile, err
	}
	return c, SourceFile, nil
}

// SessionFromHeader extracts _session_id from a raw Cookie header value.
func SessionFromHeader(s string) string {
	return ParseCookieHeader(s)[SessionCookie]
}

// ParseCookieHeader turns "a=1; b=2" into a jar. Pairs without '=' are
// dropped; a leading "Cookie:" label is tolerated.
func ParseCookieHeader(s string) map[string]string {
	s = strings.TrimSpace(s)
	if len(s) >= len("cookie:") && strings.EqualFold(s[:len("cookie:")], "cookie:") {
		s = strings.TrimSpace(s[len("cookie:"):])
	}
	jar := map[string]string{}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		name, value, ok := strings.Cut(part, "=")
		if !ok || strings.TrimSpace(name) == "" {
			continue
		}
		jar[strings.TrimSpace(name)] = strings.TrimSpace(value)
	}
	return jar
}
