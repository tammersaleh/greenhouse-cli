package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/auth"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// validationPath is the page login and status fetch to prove a session.
const validationPath = "/dashboard"

// AuthCmd groups session management.
type AuthCmd struct {
	Login  AuthLoginCmd  `cmd:"" help:"Capture the Greenhouse browser session."`
	Logout AuthLogoutCmd `cmd:"" help:"Delete the stored session."`
	Status AuthStatusCmd `cmd:"" help:"Validate the stored session and show who it belongs to."`
}

// AuthLoginCmd captures _session_id from Chrome or stdin, validates it,
// and stores it.
type AuthLoginCmd struct {
	Chrome  bool   `help:"Read the session cookie from Google Chrome (prompts once for the Chrome Safe Storage keychain item)."`
	Profile string `help:"Chrome profile directory (e.g. 'Profile 1'). Default: every profile, first that authenticates wins."`
	Stdin   bool   `help:"Read a raw Cookie header value from stdin instead."`
}

// Run performs the login.
func (c *AuthLoginCmd) Run(cli *CLI) error {
	if c.Chrome == c.Stdin {
		return InvalidFlags("pass exactly one of --chrome or --stdin",
			"'greenhouse auth login --chrome' reads Chrome's cookie store; '--stdin' takes a Cookie header value, e.g. copied from DevTools.")
	}
	if c.Profile != "" && !c.Chrome {
		return InvalidFlags("--profile only applies to --chrome", "Drop --profile, or use 'greenhouse auth login --chrome --profile NAME'.")
	}
	ctx, cancel := cli.Context()
	defer cancel()

	creds := &auth.Credentials{Host: cli.APIURL, Cookies: map[string]string{}}
	var err error
	switch {
	case c.Chrome:
		err = c.loginChrome(ctx, cli, creds)
	case c.Stdin:
		err = c.loginStdin(ctx, cli, creds)
	}
	if err != nil {
		return err
	}

	path, err := cli.credsPath()
	if err != nil {
		return err
	}
	if err := auth.Save(path, creds); err != nil {
		return err
	}
	row := statusRow(creds, auth.SourceFile, path)
	row["logged_in"] = true
	p := cli.NewPrinter()
	if err := p.PrintItem(row, "logged_in"); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

func (c *AuthLoginCmd) loginStdin(ctx context.Context, cli *CLI, creds *auth.Credentials) error {
	raw, err := io.ReadAll(bufio.NewReader(cli.Stdin()))
	if err != nil {
		return err
	}
	sid := auth.SessionFromHeader(string(raw))
	if sid == "" {
		return &output.Error{
			Err:    "missing_session_cookie",
			Detail: "the pasted Cookie header holds no " + auth.SessionCookie,
			Hint:   "Copy the Cookie header from any app6.greenhouse.io request in DevTools; only " + auth.SessionCookie + " is kept.",
			Code:   output.ExitAuth,
		}
	}
	uid, err := cli.validate(ctx, sid)
	if err != nil {
		return cli.ClassifyError(err)
	}
	creds.Cookies[auth.SessionCookie] = sid
	creds.UserID = uid
	creds.AuthMethod = "stdin"
	return nil
}

// loginChrome validates every candidate profile over the network; the
// first that authenticates wins. A non-auth failure stops the scan.
func (c *AuthLoginCmd) loginChrome(ctx context.Context, cli *CLI, creds *auth.Credentials) error {
	sessions, err := auth.ChromeSessions(auth.ChromeOptions{UserDataDir: cli.chromeDir, Profile: c.Profile, Host: hostOf(cli.APIURL)})
	if err != nil {
		hint := "Sign in to Greenhouse in Chrome, then rerun."
		if errors.Is(err, auth.ErrChromeRead) {
			hint = "The Chrome Safe Storage password did not decrypt the cookie. Allow the keychain prompt, or set " + auth.EnvChromePassword + " to the value of 'security find-generic-password -s \"Chrome Safe Storage\" -w'."
		}
		return &output.Error{Err: "chrome_auth_failed", Detail: err.Error(), Hint: hint, Code: output.ExitAuth}
	}
	var tried []string
	for _, s := range sessions {
		tried = append(tried, s.Profile)
		uid, err := cli.validate(ctx, s.SessionID)
		if err != nil {
			if oErr := cli.ClassifyError(err); oErr.Code != output.ExitAuth {
				return oErr
			}
			continue
		}
		creds.Cookies[auth.SessionCookie] = s.SessionID
		creds.UserID = uid
		creds.AuthMethod = "chrome:" + s.Profile
		return nil
	}
	return &output.Error{
		Err:    "not_authed",
		Detail: fmt.Sprintf("Greenhouse rejected the session in every Chrome profile tried (%s)", strings.Join(tried, ", ")),
		Hint:   "Sign in to Greenhouse in Chrome again, then rerun 'greenhouse auth login --chrome'.",
		Code:   output.ExitAuth,
	}
}

// AuthLogoutCmd deletes the credentials file.
type AuthLogoutCmd struct{}

// Run deletes the file.
func (c *AuthLogoutCmd) Run(cli *CLI) error {
	path, err := cli.credsPath()
	if err != nil {
		return err
	}
	if err := auth.Delete(path); err != nil {
		return err
	}
	p := cli.NewPrinter()
	if err := p.PrintItem(map[string]any{"logged_out": true, "path": path}, "logged_out"); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

// AuthStatusCmd validates the stored session over the network. The cookie
// carries no expiry, so a file-only check would say nothing.
type AuthStatusCmd struct{}

// Run prints one status row. Exit 2 when nothing is stored or the session
// is dead.
func (c *AuthStatusCmd) Run(cli *CLI) error {
	ctx, cancel := cli.Context()
	defer cancel()
	path, creds, source, err := cli.resolveCredentials()
	if err != nil {
		return err
	}
	uid, err := cli.validate(ctx, creds.SessionID())
	if err != nil {
		return cli.ClassifyError(err)
	}
	creds.UserID = uid
	p := cli.NewPrinter()
	if err := p.PrintItem(statusRow(creds, source, path)); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

// validate fetches the dashboard with sid and returns the user id it
// reports.
func (c *CLI) validate(ctx context.Context, sid string) (int64, error) {
	body, err := c.newClient(sid).GetHTML(ctx, validationPath)
	if err != nil {
		return 0, err
	}
	return greenhouse.UserID(body)
}

func statusRow(c *auth.Credentials, source auth.Source, path string) map[string]any {
	row := map[string]any{
		"source":      string(source),
		"auth_method": c.AuthMethod,
		"user_id":     c.UserID,
	}
	if source == auth.SourceFile {
		row["path"] = path
		row["saved_at"] = c.SavedAt
	}
	return row
}

// hostOf returns the host of apiURL for the Chrome host_key filter.
func hostOf(apiURL string) string {
	u, err := url.Parse(apiURL)
	if err != nil || u.Hostname() == "" {
		return apiURL
	}
	return u.Hostname()
}
