package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// AuthError means Greenhouse rejected the session: a 401 or a redirect to
// the sign-in page.
type AuthError struct {
	Detail string
}

func (e *AuthError) Error() string { return "not authenticated: " + e.Detail }

// ForbiddenError is a 403: the session is valid but the user lacks
// permission for the resource.
type ForbiddenError struct {
	Endpoint string
}

func (e *ForbiddenError) Error() string { return "forbidden: " + e.Endpoint }

// NotFoundError is a 404. Commands map it to their resource's `*_not_found`
// code; ClassifyError's generic `not_found` is the fallback.
type NotFoundError struct {
	Endpoint string
}

func (e *NotFoundError) Error() string { return "not found: " + e.Endpoint }

// RateLimitError means the retry budget ran out on 429 or on Cloudflare
// challenge pages.
type RateLimitError struct {
	Endpoint string
	Attempts int
	Err      error
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("rate limited after %d attempts on %s", e.Attempts, e.Endpoint)
}

func (e *RateLimitError) Unwrap() error { return e.Err }

// HTTPError is a status that is neither auth, not-found, nor retryable, or a
// retryable 5xx after the budget ran out. Detail, when set, is a sanitized
// excerpt of the response body (a JSON error field or plain text, capped,
// never an HTML page).
type HTTPError struct {
	Status   int
	Endpoint string
	Detail   string
}

func (e *HTTPError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("HTTP %d from %s: %s", e.Status, e.Endpoint, e.Detail)
	}
	return fmt.Sprintf("HTTP %d from %s", e.Status, e.Endpoint)
}

// ParseError is a 2xx whose body is not what the endpoint promised.
type ParseError struct {
	Endpoint string
	Err      error
}

func (e *ParseError) Error() string { return "parse error: " + e.Err.Error() }
func (e *ParseError) Unwrap() error { return e.Err }

// LoginHint is the recovery command for every auth failure.
const LoginHint = "Sign in to Greenhouse in Chrome, then run 'greenhouse auth login --chrome' (or --stdin)"

// ClassifyError maps a transport error to an output.Error with the
// documented exit code. Err is always a stable code, never Go error text.
func ClassifyError(err error) *output.Error {
	var authErr *AuthError
	if errors.As(err, &authErr) {
		return &output.Error{Err: "not_authed", Detail: authErr.Detail, Hint: LoginHint, Code: output.ExitAuth}
	}
	var fe *ForbiddenError
	if errors.As(err, &fe) {
		return &output.Error{
			Err:      "forbidden",
			Detail:   "The session is valid but this user cannot access " + fe.Endpoint,
			Endpoint: fe.Endpoint,
			Code:     output.ExitGeneral,
		}
	}
	var nf *NotFoundError
	if errors.As(err, &nf) {
		return &output.Error{Err: "not_found", Detail: nf.Error(), Endpoint: nf.Endpoint, Code: output.ExitGeneral}
	}
	var rl *RateLimitError
	if errors.As(err, &rl) {
		return &output.Error{
			Err:      "rate_limited",
			Detail:   rl.Error(),
			Hint:     "Greenhouse or Cloudflare is throttling. Wait a minute and rerun; resume from next_cursor if the trailer has one.",
			Endpoint: rl.Endpoint,
			Code:     output.ExitRateLimit,
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &output.Error{
			Err:    "timeout",
			Detail: err.Error(),
			Hint:   "A request or the --timeout budget expired. Rerun; raise --timeout if it is set.",
			Code:   output.ExitGeneral,
		}
	}
	var pe *ParseError
	if errors.As(err, &pe) {
		return &output.Error{
			Err:      "parse_error",
			Detail:   pe.Error(),
			Hint:     "The response was not the shape Greenhouse served during discovery. Rerun with --trace; the endpoint may have changed.",
			Endpoint: pe.Endpoint,
			Code:     output.ExitGeneral,
		}
	}
	var he *HTTPError
	if errors.As(err, &he) {
		return &output.Error{Err: "http_error", Detail: he.Error(), Endpoint: he.Endpoint, Code: output.ExitGeneral}
	}
	var urlErr *url.Error
	var opErr *net.OpError
	var netErr net.Error
	if errors.As(err, &urlErr) || errors.As(err, &opErr) || errors.As(err, &netErr) {
		return &output.Error{Err: "network_error", Detail: err.Error(), Code: output.ExitNetwork}
	}
	return &output.Error{Err: "unknown_error", Detail: err.Error(), Code: output.ExitGeneral}
}
