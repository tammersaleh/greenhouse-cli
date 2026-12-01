// Package cmd wires the Kong command tree to the Greenhouse client.
package cmd

import (
	"context"
	"io"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/auth"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// CLI is the root command.
type CLI struct {
	Fields  string        `help:"Comma-separated list of top-level fields to include." env:"GREENHOUSE_FIELDS"`
	Quiet   bool          `short:"q" help:"Suppress stdout output (exit code and stderr only)."`
	Timeout time.Duration `help:"Overall command timeout (e.g. 30s, 2m). Zero means no timeout." env:"GREENHOUSE_TIMEOUT"`
	Trace   bool          `help:"Emit structured diagnostics (endpoint, latency, retries) to stderr as JSONL."`
	APIURL  string        `name:"api-url" env:"GREENHOUSE_API_URL" default:"https://app6.greenhouse.io" help:"Greenhouse host."`

	// Test seams.
	out             io.Writer
	err             io.Writer
	in              io.Reader
	credentialsPath string
	chromeDir       string
	retryAttempts   int
	retryBaseDelay  time.Duration
	httpClient      *http.Client
	downloadClient  *http.Client
	now             func() time.Time

	Auth         AuthCmd         `cmd:"" help:"Manage the Greenhouse session."`
	Job          JobCmd          `cmd:"" help:"Jobs: list, pipeline counts, task counts."`
	Candidate    CandidateCmd    `cmd:"" help:"Candidates: list a job's candidate table."`
	Review       ReviewCmd       `cmd:"" help:"Review queues: applications awaiting review."`
	Application  ApplicationCmd  `cmd:"" help:"Applications: detail, scorecards, stages, interviews, activity, documents."`
	Scorecard    ScorecardCmd    `cmd:"" help:"Interview scorecards: submit."`
	TrackingLink TrackingLinkCmd `cmd:"" name:"tracking-link" help:"Job post tracking links: sources, create."`
	Version      VersionCmd      `cmd:"" help:"Show version."`
}

// Context returns a context honoring --timeout and --trace.
func (c *CLI) Context() (context.Context, context.CancelFunc) {
	ctx := context.Background()
	if c.Trace {
		ctx = api.WithTracer(ctx, api.NewJSONLinesTracer(c.stderr()))
	}
	if c.Timeout > 0 {
		return context.WithTimeout(ctx, c.Timeout)
	}
	return ctx, func() {}
}

func (c *CLI) stdout() io.Writer {
	if c.out != nil {
		return c.out
	}
	return os.Stdout
}

func (c *CLI) stderr() io.Writer {
	if c.err != nil {
		return c.err
	}
	return os.Stderr
}

// Stdin returns the input reader.
func (c *CLI) Stdin() io.Reader {
	if c.in != nil {
		return c.in
	}
	return os.Stdin
}

// SetOutput overrides stdout/stderr for tests.
func (c *CLI) SetOutput(out, errW io.Writer) { c.out, c.err = out, errW }

// SetInput overrides stdin for tests.
func (c *CLI) SetInput(in io.Reader) { c.in = in }

// SetCredentialsPath overrides the credentials file for tests.
func (c *CLI) SetCredentialsPath(p string) { c.credentialsPath = p }

// SetChromeDir overrides Chrome's user data dir for tests.
func (c *CLI) SetChromeDir(p string) { c.chromeDir = p }

// SetHTTPClients overrides the session and download transports for tests
// (a TLS fake needs its certificate trusted). Either may be nil.
func (c *CLI) SetHTTPClients(session, download *http.Client) {
	c.httpClient, c.downloadClient = session, download
}

// SetRetry overrides the retry budget and first backoff for tests.
func (c *CLI) SetRetry(attempts int, baseDelay time.Duration) {
	c.retryAttempts, c.retryBaseDelay = attempts, baseDelay
}

// SetNow overrides the clock for tests.
func (c *CLI) SetNow(now func() time.Time) { c.now = now }

// ParsedFields splits --fields.
func (c *CLI) ParsedFields() []string {
	if c.Fields == "" {
		return nil
	}
	var out []string
	for _, f := range strings.Split(c.Fields, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// NewPrinter builds a Printer from the global flags.
func (c *CLI) NewPrinter() *output.Printer {
	return &output.Printer{Out: c.stdout(), Err: c.stderr(), Quiet: c.Quiet, Fields: c.ParsedFields()}
}

func (c *CLI) credsPath() (string, error) {
	if c.credentialsPath != "" {
		return c.credentialsPath, nil
	}
	return auth.DefaultPath()
}

// resolveCredentials returns the stored session (or the GREENHOUSE_COOKIE
// override) as a not_authed error when there is none.
func (c *CLI) resolveCredentials() (string, *auth.Credentials, auth.Source, error) {
	path, err := c.credsPath()
	if err != nil {
		return "", nil, "", err
	}
	creds, source, err := auth.Resolve(path)
	if err != nil {
		return "", nil, "", &output.Error{
			Err:    "not_authed",
			Detail: err.Error(),
			Hint:   "Run 'greenhouse auth login --chrome' (or --stdin), or set " + auth.EnvCookie,
			Code:   output.ExitAuth,
		}
	}
	// A session is bound to the host it was captured for; never send it
	// elsewhere.
	if source == auth.SourceFile && normalizeHost(creds.Host) != normalizeHost(c.APIURL) {
		return "", nil, "", &output.Error{
			Err:    "not_authed",
			Detail: "the stored session was saved for " + creds.Host + ", not " + c.APIURL,
			Hint:   "Run 'greenhouse auth login --chrome' with the same --api-url, or set " + auth.EnvCookie,
			Code:   output.ExitAuth,
		}
	}
	return path, creds, source, nil
}

func normalizeHost(u string) string {
	return strings.TrimRight(strings.ToLower(u), "/")
}

// newClient builds a transport for one session cookie.
func (c *CLI) newClient(sessionID string) *api.Client {
	opts := []api.Option{api.WithVersion(resolveVersion(Version, debug.ReadBuildInfo))}
	if c.retryAttempts > 0 {
		opts = append(opts, api.WithRetry(c.retryAttempts, c.retryBaseDelay))
	}
	if c.httpClient != nil {
		opts = append(opts, api.WithHTTPClient(c.httpClient))
	}
	if c.downloadClient != nil {
		opts = append(opts, api.WithDownloadClient(c.downloadClient))
	}
	return api.New(c.APIURL, sessionID, opts...)
}

// PageURL builds row url fields from the same host the client talks to.
func (c *CLI) PageURL() greenhouse.PageURL {
	return greenhouse.NewPageURL(c.APIURL)
}

// NewClient resolves the session and builds a client for it.
func (c *CLI) NewClient() (*api.Client, error) {
	_, creds, _, err := c.resolveCredentials()
	if err != nil {
		return nil, err
	}
	return c.newClient(creds.SessionID()), nil
}

// sessionUserID is the stored user id of the session, saved at login. It
// is 0 when the session comes from GREENHOUSE_COOKIE, which carries no
// identity; callers treat 0 as unknown.
func (c *CLI) sessionUserID() (int64, error) {
	_, creds, _, err := c.resolveCredentials()
	if err != nil {
		return 0, err
	}
	return creds.UserID, nil
}

// ClassifyError maps an error to the documented exit code.
func (c *CLI) ClassifyError(err error) *output.Error {
	var oErr *output.Error
	if asOutputError(err, &oErr) {
		return oErr
	}
	var pe *greenhouse.ParseError
	if asParseError(err, &pe) {
		return &output.Error{
			Err:    "parse_error",
			Detail: pe.Error(),
			Hint:   "The page lacked the markup Greenhouse served during discovery. Rerun with --trace; the endpoint may have changed.",
			Code:   output.ExitGeneral,
		}
	}
	return api.ClassifyError(err)
}
