// Package api is the Greenhouse web-app transport: one session cookie,
// redirects never followed, backoff on throttling and Cloudflare challenges.
// It returns raw responses; internal/greenhouse owns decoding.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the tenant host. --api-url overrides it.
const DefaultBaseURL = "https://app6.greenhouse.io"

// SessionCookie is the only cookie Greenhouse needs.
const SessionCookie = "_session_id"

const (
	defaultMaxAttempts = 5
	defaultBaseDelay   = 500 * time.Millisecond
	maxRetryDelay      = 30 * time.Second
	maxBody            = 32 << 20
	signInPath         = "/users/sign_in"
	challengeMarker    = "Just a moment..."
)

// Mode selects the request headers.
type Mode int

const (
	// ModeJSON sends the XHR headers the Rails app keys JSON responses on.
	ModeJSON Mode = iota
	// ModeHTML is a plain GET for a server-rendered page.
	ModeHTML
)

// Response is a raw answer: a 2xx, or a 3xx that is not the sign-in
// redirect (the application resolver reads Location from one).
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Client talks to one Greenhouse host with one session cookie.
type Client struct {
	baseURL     string
	http        *http.Client
	sessionID   string
	userAgent   string
	maxAttempts int
	baseDelay   time.Duration
	sleep       func(context.Context, time.Duration) error
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the transport. Redirects are never followed.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithRetry sets the attempt budget and first backoff delay.
func WithRetry(attempts int, baseDelay time.Duration) Option {
	return func(c *Client) {
		if attempts > 0 {
			c.maxAttempts = attempts
		}
		c.baseDelay = baseDelay
	}
}

// WithVersion sets the version in the User-Agent.
func WithVersion(v string) Option {
	return func(c *Client) { c.userAgent = "greenhouse-cli/" + v }
}

// New builds a client for baseURL authenticating with sessionID.
func New(baseURL, sessionID string, opts ...Option) *Client {
	c := &Client{
		baseURL:     strings.TrimRight(baseURL, "/"),
		sessionID:   sessionID,
		userAgent:   "greenhouse-cli/dev",
		maxAttempts: defaultMaxAttempts,
		baseDelay:   defaultBaseDelay,
		sleep:       sleepCtx,
	}
	for _, o := range opts {
		o(c)
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 60 * time.Second}
	}
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return c
}

// GetJSON fetches path with the XHR headers and decodes the body into out.
// A non-2xx that survived classification is an HTTPError; a body that is
// not JSON is a ParseError.
func (c *Client) GetJSON(ctx context.Context, path string, out any) error {
	resp, err := c.Get(ctx, path, ModeJSON)
	if err != nil {
		return err
	}
	if resp.Status/100 != 2 {
		return &HTTPError{Status: resp.Status, Endpoint: endpointOf(path)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return &ParseError{Endpoint: endpointOf(path), Err: err}
	}
	return nil
}

// GetHTML fetches path as a page and returns the body of a 2xx.
func (c *Client) GetHTML(ctx context.Context, path string) ([]byte, error) {
	resp, err := c.Get(ctx, path, ModeHTML)
	if err != nil {
		return nil, err
	}
	if resp.Status/100 != 2 {
		return nil, &HTTPError{Status: resp.Status, Endpoint: endpointOf(path)}
	}
	return resp.Body, nil
}

// Get performs one GET with retries and classifies the status. 401 and the
// sign-in redirect are AuthError, 403 ForbiddenError, 404 NotFoundError,
// 429/502/503/504 and Cloudflare challenge bodies are retried.
func (c *Client) Get(ctx context.Context, path string, mode Mode) (*Response, error) {
	endpoint := endpointOf(path)
	var lastErr error
	for attempt := 1; attempt <= c.maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, c.retryDelay(attempt-1, lastErr)); err != nil {
				return nil, err
			}
		}
		start := time.Now()
		resp, doErr := c.do(ctx, path, mode)
		ev := map[string]any{
			"method": http.MethodGet, "path": path, "attempt": attempt,
			"latency_ms": time.Since(start).Milliseconds(),
		}
		if resp != nil {
			ev["status"] = resp.Status
			ev["bytes"] = len(resp.Body)
		}
		if doErr != nil {
			ev["error"] = doErr.Error()
		}
		TracerFrom(ctx).Event("http", ev)
		if doErr != nil {
			return nil, doErr
		}

		switch {
		case isChallenge(resp):
			lastErr = &retryable{status: resp.Status, retryAfter: retryAfterFrom(resp.Header), challenge: true}
			continue
		case resp.Status == http.StatusUnauthorized:
			return nil, &AuthError{Detail: fmt.Sprintf("HTTP %d from %s", resp.Status, endpoint)}
		case resp.Status/100 == 3 && isSignInLocation(resp.Header.Get("Location")):
			return nil, &AuthError{Detail: fmt.Sprintf("%s redirected to the sign-in page", endpoint)}
		case resp.Status == http.StatusForbidden:
			return nil, &ForbiddenError{Endpoint: endpoint}
		case resp.Status == http.StatusNotFound:
			return nil, &NotFoundError{Endpoint: endpoint}
		case RetryableStatus(resp.Status):
			lastErr = &retryable{status: resp.Status, retryAfter: retryAfterFrom(resp.Header)}
			continue
		case resp.Status >= 400:
			return nil, &HTTPError{Status: resp.Status, Endpoint: endpoint}
		}
		return resp, nil
	}

	var rs *retryable
	if errors.As(lastErr, &rs) && !rs.challenge && rs.status != http.StatusTooManyRequests {
		return nil, &HTTPError{Status: rs.status, Endpoint: endpoint}
	}
	return nil, &RateLimitError{Endpoint: endpoint, Attempts: c.maxAttempts, Err: lastErr}
}

// RetryableStatus reports whether Get retries status instead of returning
// it. An HTTPError carrying one of these statuses means the retry budget
// ran out, not that the server rejected the request outright.
func RetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (c *Client) do(ctx context.Context, path string, mode Mode) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	if mode == ModeJSON {
		req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
	} else {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	}
	if c.sessionID != "" {
		req.Header.Set("Cookie", SessionCookie+"="+c.sessionID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

// isSignInLocation reports whether a redirect Location is the Devise
// sign-in page: path /users/sign_in with an optional trailing slash or
// .json suffix, on any host.
func isSignInLocation(location string) bool {
	if location == "" {
		return false
	}
	u, err := url.Parse(location)
	if err != nil {
		return false
	}
	p := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".json")
	return p == signInPath
}

// isChallenge identifies a Cloudflare interstitial by its title. Only a
// positive match retries; any other HTML is the caller's parse problem.
func isChallenge(resp *Response) bool {
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/html") && ct != "" {
		return false
	}
	head := resp.Body
	if len(head) > 4096 {
		head = head[:4096]
	}
	return strings.Contains(string(head), challengeMarker)
}

func endpointOf(path string) string {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		return path[:i]
	}
	return path
}

type retryable struct {
	status     int
	retryAfter time.Duration
	challenge  bool
}

func (e *retryable) Error() string {
	if e.challenge {
		return fmt.Sprintf("HTTP %d Cloudflare challenge", e.status)
	}
	return fmt.Sprintf("HTTP %d", e.status)
}

func retryAfterFrom(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

func (c *Client) retryDelay(attempt int, lastErr error) time.Duration {
	var rs *retryable
	if errors.As(lastErr, &rs) && rs.retryAfter > 0 {
		return min(rs.retryAfter, maxRetryDelay)
	}
	d := min(c.baseDelay*time.Duration(1<<uint(attempt-1)), maxRetryDelay)
	if d <= 0 {
		return 0
	}
	jitter := time.Duration(rand.Int64N(int64(d)/2 + 1))
	return d - d/4 + jitter
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
