package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// DownloadError is a presigned download that did not produce a complete
// body. Status is the final HTTP status, or 0 for a rejected URL, a
// transport failure, or a failure while copying the body. Cause never
// contains the URL: a presigned URL carries its signature and the file
// name in the query string.
type DownloadError struct {
	Status int
	Cause  string
}

func (e *DownloadError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return e.Cause
}

// downloadRetryable is the retry policy for a presigned GET: the same
// transient statuses as Greenhouse plus 500, which S3 answers for its own
// transient errors. GET of a presigned URL is idempotent and the URL lives
// an hour, so the same URL is retried.
func downloadRetryable(status int) bool {
	return status == http.StatusInternalServerError || RetryableStatus(status)
}

// Download streams the body of rawURL into dst and returns the bytes
// written. The request goes through a client that is structurally separate
// from the Greenhouse session: no cookie jar, no Cookie, CSRF, or XHR
// headers, redirects never followed (a 3xx is a DownloadError). rawURL must
// be an absolute https URL. Transient statuses retry under the client's
// attempt budget and backoff; nothing else does. The trace event carries
// scheme, host, and path only, never the query string. A context error is
// returned as-is so the caller can stop.
func (c *Client) Download(ctx context.Context, rawURL string, dst io.Writer) (int64, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !u.IsAbs() || u.Scheme != "https" || u.Host == "" {
		return 0, &DownloadError{Cause: "download URL is not an absolute https URL"}
	}
	var lastErr error
	for attempt := 1; attempt <= c.maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.sleep(ctx, c.retryDelay(attempt-1, lastErr)); err != nil {
				return 0, err
			}
		}
		n, status, retryAfter, err := c.downloadOnce(ctx, rawURL, u, attempt, dst)
		switch {
		case err != nil:
			return n, err
		case downloadRetryable(status):
			lastErr = &retryable{status: status, retryAfter: retryAfter}
			continue
		case status/100 != 2:
			return 0, &DownloadError{Status: status}
		}
		return n, nil
	}
	var rs *retryable
	if errors.As(lastErr, &rs) {
		return 0, &DownloadError{Status: rs.status}
	}
	return 0, &DownloadError{Cause: "retry budget exhausted"}
}

// downloadOnce performs one attempt. A non-nil error is final: a context
// error, or a DownloadError for a transport or copy failure. Otherwise the
// caller decides from status; the body was copied to dst only on a 2xx.
func (c *Client) downloadOnce(ctx context.Context, rawURL string, u *url.URL, attempt int, dst io.Writer) (n int64, status int, retryAfter time.Duration, err error) {
	ev := map[string]any{
		"method": http.MethodGet, "scheme": u.Scheme, "host": u.Host, "path": u.EscapedPath(), "attempt": attempt,
	}
	start := time.Now()
	defer func() {
		ev["latency_ms"] = time.Since(start).Milliseconds()
		if status != 0 {
			ev["status"] = status
		}
		if n != 0 {
			ev["bytes"] = n
		}
		if err != nil {
			ev["error"] = sanitizeTransportError(err)
		}
		TracerFrom(ctx).Event("download", ev)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, 0, 0, &DownloadError{Cause: "building the download request failed"}
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "*/*")
	resp, err := c.download.Do(req)
	if err != nil {
		return 0, 0, 0, downloadFailure(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	status, retryAfter = resp.StatusCode, retryAfterFrom(resp.Header)
	if status/100 != 2 {
		// Drain a little so the connection can be reused; the body of an
		// error response is never written to dst.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return 0, status, retryAfter, nil
	}
	n, err = io.Copy(dst, resp.Body)
	if err != nil {
		return n, status, retryAfter, downloadFailure(ctx, err)
	}
	return n, status, retryAfter, nil
}

// downloadFailure returns the context's error when it has expired, and a
// DownloadError with a sanitized cause otherwise.
func downloadFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	return &DownloadError{Cause: sanitizeTransportError(err)}
}

// sanitizeTransportError reduces a transport error to text without the
// URL. url.Error.Error() embeds the full URL, so its inner error is used;
// a net.OpError is reported as its operation and the inner cause.
func sanitizeTransportError(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		err = urlErr.Err
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Err != nil {
		return opErr.Op + ": " + opErr.Err.Error()
	}
	var de *DownloadError
	if errors.As(err, &de) {
		return de.Error()
	}
	return err.Error()
}
