// Package cmd wires the Kong command tree to the Greenhouse client.
package cmd

import (
	"context"
	"io"
	"os"
	"strings"
	"time"

	"github.com/tammersaleh/greenhouse-cli/internal/output"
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

	Version VersionCmd `cmd:"" help:"Show version."`
}

// Context returns a context honoring --timeout.
func (c *CLI) Context() (context.Context, context.CancelFunc) {
	ctx := context.Background()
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

// ClassifyError maps an error to the documented exit code.
func (c *CLI) ClassifyError(err error) *output.Error {
	var oErr *output.Error
	if asOutputError(err, &oErr) {
		return oErr
	}
	return &output.Error{Err: "general_error", Detail: err.Error(), Code: output.ExitGeneral}
}
