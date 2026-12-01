// Package api is the Greenhouse web-app transport: one session cookie,
// redirects never followed, backoff on throttling and Cloudflare challenges.
// It returns raw responses; internal/greenhouse owns decoding.
package api

import (
	"bytes"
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
	"sync"
	"time"
	"unicode/utf8"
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
	throttleBody       = "Retry later"
	csrfPath           = "/dashboard"
	maxDetail          = 200
)

// ErrAlreadyDone is returned by PostJSON when the beforeRetry check
// reported that the write had already landed, so no further POST was sent.
// The caller owns whatever the check observed.
var ErrAlreadyDone = errors.New("write already landed")

// NotSentError wraps a PostJSON failure that happened before any POST left
// the client (encoding the body, fetching the CSRF token). The write
// definitely did not happen. errors.As sees through it to the cause.
type NotSentError struct {
	Err error
}

func (e *NotSentError) Error() string { return e.Err.Error() }
func (e *NotSentError) Unwrap() error { return e.Err }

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
	download    *http.Client
	sessionID   string
	userAgent   string
	maxAttempts int
	baseDelay   time.Duration
	sleep       func(context.Context, time.Duration) error

	csrfMu    sync.Mutex
	csrfToken string
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the transport. Redirects are never followed.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithDownloadClient replaces the transport presigned downloads use. New
// clears its cookie jar and disables redirects whatever is passed.
func WithDownloadClient(h *http.Client) Option { return func(c *Client) { c.download = h } }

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
	// Presigned downloads never share the session: a separate client with
	// no jar, and the cookie is only ever set by do, which this client
	// never runs through.
	if c.download == nil {
		c.download = &http.Client{Timeout: 5 * time.Minute}
	}
	c.download.Jar = nil
	c.download.CheckRedirect = func(*http.Request, []*http.Request) error {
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
// 429/502/503/504, Cloudflare challenge bodies, and 2xx "Retry later" bodies are retried.
func (c *Client) Get(ctx context.Context, path string, mode Mode) (*Response, error) {
	return c.request(ctx, http.MethodGet, path, mode, nil, nil)
}

// PostJSON sends body as JSON to path with the XHR headers and the CSRF
// token (fetched once per client from the dashboard) and decodes a 2xx into
// out. Retries follow Get's policy, except that beforeRetry runs before
// every attempt after the first: (true, nil) means the write already
// landed, so the loop stops and returns ErrAlreadyDone without posting
// again; a non-nil error aborts the loop and is returned as-is. A failure
// before the first POST is a NotSentError. A non-2xx that survived
// classification is an HTTPError whose Detail is a sanitized excerpt of
// the body (GET leaves Detail empty). Neither the token nor the body
// reaches the tracer.
func (c *Client) PostJSON(ctx context.Context, path string, body any, out any, beforeRetry func(context.Context) (bool, error)) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return &NotSentError{Err: fmt.Errorf("encoding request body: %w", err)}
	}
	return c.post(ctx, path, &postBody{contentType: "application/json", payload: payload}, out, beforeRetry)
}

// PostJSONOnce is PostJSON for a write that must never be replayed: the POST
// is sent exactly once, whatever the answer. A status or body Get would
// retry (429, 502/503/504, a Cloudflare challenge, "Retry later") ends the
// call after that one attempt with the error an exhausted budget gives. The
// HTTPError carries no Detail, because the excerpt is the server's words and
// may quote the request. The caller establishes the outcome with GETs.
func (c *Client) PostJSONOnce(ctx context.Context, path string, body any, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return &NotSentError{Err: fmt.Errorf("encoding request body: %w", err)}
	}
	return c.post(ctx, path, &postBody{contentType: "application/json", payload: payload, once: true}, out, nil)
}

// PostForm sends form as application/x-www-form-urlencoded to path with
// the same headers, token, and retry policy as PostJSON, and decodes a 2xx
// into out. There is no beforeRetry hook: it is for endpoints that are
// idempotent on their own, where the replay is the check. The body never
// reaches the tracer.
func (c *Client) PostForm(ctx context.Context, path string, form url.Values, out any) error {
	return c.post(ctx, path, &postBody{contentType: "application/x-www-form-urlencoded", payload: []byte(form.Encode())}, out, nil)
}

// post is the shared POST: CSRF token, request loop, status and decode.
func (c *Client) post(ctx context.Context, path string, body *postBody, out any, beforeRetry func(context.Context) (bool, error)) error {
	token, err := c.csrf(ctx)
	if err != nil {
		return &NotSentError{Err: err}
	}
	body.csrfToken = token
	resp, err := c.request(ctx, http.MethodPost, path, ModeJSON, body, beforeRetry)
	if err != nil {
		return err
	}
	if resp.Status/100 != 2 {
		return &HTTPError{Status: resp.Status, Endpoint: endpointOf(path), Detail: body.detail(resp)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Body, out); err != nil {
		return &ParseError{Endpoint: endpointOf(path), Err: err}
	}
	return nil
}

// csrf returns the cached CSRF token, fetching it from the dashboard's
// <meta name="csrf-token"> on first use. A dashboard without the meta is a
// ParseError on /dashboard.
func (c *Client) csrf(ctx context.Context) (string, error) {
	c.csrfMu.Lock()
	defer c.csrfMu.Unlock()
	if c.csrfToken != "" {
		return c.csrfToken, nil
	}
	page, err := c.GetHTML(ctx, csrfPath)
	if err != nil {
		return "", err
	}
	token, ok := parseCSRFToken(page)
	if !ok {
		return "", &ParseError{Endpoint: csrfPath, Err: errors.New("no <meta name=\"csrf-token\"> on the dashboard")}
	}
	c.csrfToken = token
	return token, nil
}

// postBody is what a POST sends beyond the GET headers. Kept out of the
// trace event by construction: request only logs method, path, and status.
type postBody struct {
	contentType string
	payload     []byte
	csrfToken   string
	// once sends the POST a single time and keeps the response body out of
	// the error (PostJSONOnce).
	once bool
}

// detail is the error excerpt of a failed POST: empty for a once POST.
func (p *postBody) detail(resp *Response) string {
	if p.once {
		return ""
	}
	return sanitizeDetail(resp)
}

// request is the retry loop shared by Get and PostJSON.
func (c *Client) request(ctx context.Context, method, path string, mode Mode, post *postBody, beforeRetry func(context.Context) (bool, error)) (*Response, error) {
	endpoint := endpointOf(path)
	var lastErr error
	attempts := c.maxAttempts
	if post != nil && post.once {
		attempts = 1
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, c.retryDelay(attempt-1, lastErr)); err != nil {
				return nil, err
			}
			if beforeRetry != nil {
				done, err := beforeRetry(ctx)
				if err != nil {
					return nil, err
				}
				if done {
					return nil, ErrAlreadyDone
				}
			}
		}
		start := time.Now()
		resp, doErr := c.do(ctx, method, path, mode, post)
		ev := map[string]any{
			"method": method, "path": path, "attempt": attempt,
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
		case isThrottled(resp):
			lastErr = &retryable{status: resp.Status, retryAfter: retryAfterFrom(resp.Header), throttled: true}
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
			he := &HTTPError{Status: resp.Status, Endpoint: endpoint}
			if post != nil {
				he.Detail = post.detail(resp)
			}
			return nil, he
		}
		return resp, nil
	}

	var rs *retryable
	if errors.As(lastErr, &rs) && !rs.challenge && !rs.throttled && rs.status != http.StatusTooManyRequests {
		return nil, &HTTPError{Status: rs.status, Endpoint: endpoint}
	}
	return nil, &RateLimitError{Endpoint: endpoint, Attempts: attempts, Err: lastErr}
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

func (c *Client) do(ctx context.Context, method, path string, mode Mode, post *postBody) (*Response, error) {
	var reqBody io.Reader
	if post != nil {
		reqBody = bytes.NewReader(post.payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	if post != nil {
		req.Header.Set("Content-Type", post.contentType)
		req.Header.Set("X-CSRF-Token", post.csrfToken)
	}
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

// isThrottled identifies the origin's own throttle answer: a 2xx whose whole
// body is "Retry later" (seen live 2026-10-15 on a candidate list page; the
// next fetch succeeded). Only the exact body matches, so any other short
// page stays the caller's parse problem.
func isThrottled(resp *Response) bool {
	if resp.Status/100 != 2 || len(resp.Body) > 64 {
		return false
	}
	return strings.TrimSpace(string(resp.Body)) == throttleBody
}

// EndpointOf is path without its query string, as errors name an endpoint.
func EndpointOf(path string) string { return endpointOf(path) }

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
	throttled  bool
}

func (e *retryable) Error() string {
	switch {
	case e.challenge:
		return fmt.Sprintf("HTTP %d Cloudflare challenge", e.status)
	case e.throttled:
		return fmt.Sprintf("HTTP %d %q body", e.status, throttleBody)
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

// sanitizeDetail reduces an error body to something safe to print: the
// JSON error or message field when the body is JSON, the text when it is
// plain text, nothing when it is (or looks like) an HTML page. Capped at
// maxDetail bytes.
func sanitizeDetail(resp *Response) string {
	body := bytes.TrimSpace(resp.Body)
	if len(body) == 0 {
		return ""
	}
	ct := resp.Header.Get("Content-Type")
	var detail string
	switch {
	case strings.Contains(ct, "json") || body[0] == '{':
		var m map[string]any
		if json.Unmarshal(body, &m) != nil {
			return ""
		}
		for _, k := range []string{"error", "message"} {
			if v, ok := m[k].(string); ok && v != "" {
				detail = v
				break
			}
		}
	case strings.Contains(ct, "html") || body[0] == '<':
		return ""
	default:
		detail = string(body)
	}
	detail = strings.TrimSpace(detail)
	if len(detail) > maxDetail {
		cut := maxDetail
		for cut > 0 && !utf8.RuneStart(detail[cut]) {
			cut--
		}
		detail = detail[:cut]
	}
	return detail
}
