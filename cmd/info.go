package cmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// infoResult is what one input produced: its rows, whether the server
// said more exists than the rows show (no cursor is known for such feeds),
// and how many of the rows are inline errors, so a mixed result still
// exits 1.
type infoResult struct {
	rows       []any
	hasMore    bool
	errorCount int
}

// infoSpec describes an info command: one or more ids as arguments, every
// one attempted in order, each echoed as input.
type infoSpec struct {
	// parse validates an input before it reaches the network and returns
	// the inline error for a malformed one.
	parse func(in string) (int64, error)
	// fetch produces the rows for one id.
	fetch func(ctx context.Context, client *api.Client, in string, id int64) (infoResult, error)
	// notFound maps a 404 to the resource's *_not_found error.
	notFound func(in, endpoint string) *output.Error
	// fatal reports whether a classified error ends the run instead of
	// becoming an inline row. Auth, rate-limit, network, and timeout errors
	// are always fatal.
	fatal func(*output.Error) bool
	// lead keys print first on every row.
	lead []string
}

// runInfo is the info-command loop. Recoverable failures become inline rows
// and exit 1; a fatal one ends the run with a trailer that names it. Rows
// a fetch returns alongside its error are printed before the error is
// handled.
func runInfo(cli *CLI, inputs []string, spec infoSpec) error {
	client, err := cli.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := cli.Context()
	defer cancel()
	p := cli.NewPrinter()
	errCount := 0
	hasMore := false
	for _, in := range inputs {
		res, err := fetchInfo(ctx, client, in, spec)
		// Rows a fetch produced before failing (files already written by
		// application documents) are printed either way, so the output
		// says what exists.
		hasMore = hasMore || res.hasMore
		errCount += res.errorCount
		for _, row := range res.rows {
			if err := p.PrintItem(row, spec.lead...); err != nil {
				return err
			}
		}
		if err != nil {
			oErr := classifyInfoError(cli, spec, in, err)
			errCount++
			if oErr.Code != output.ExitGeneral || oErr.Err == "timeout" || (spec.fatal != nil && spec.fatal(oErr)) {
				_ = p.PrintMeta(output.Meta{HasMore: hasMore, ErrorCount: errCount, Error: oErr.Err})
				return oErr
			}
			if err := p.PrintItem(oErr.AsItem(), "input", "error"); err != nil {
				return err
			}
			continue
		}
	}
	if err := p.PrintMeta(output.Meta{HasMore: hasMore, ErrorCount: errCount}); err != nil {
		return err
	}
	if errCount > 0 {
		return &output.ExitError{Code: output.ExitGeneral}
	}
	return nil
}

func fetchInfo(ctx context.Context, client *api.Client, in string, spec infoSpec) (infoResult, error) {
	id, err := spec.parse(in)
	if err != nil {
		return infoResult{}, err
	}
	return spec.fetch(ctx, client, in, id)
}

// classifyInfoError maps a per-item failure to its output error, with 404
// as the resource's not-found code and input echoed on every recoverable
// error.
func classifyInfoError(cli *CLI, spec infoSpec, in string, err error) *output.Error {
	var oErr *output.Error
	if asOutputError(err, &oErr) {
		return oErr
	}
	var nf *api.NotFoundError
	if errors.As(err, &nf) {
		return spec.notFound(in, nf.Endpoint)
	}
	oErr = cli.ClassifyError(err)
	if oErr.Code == output.ExitGeneral {
		oErr.Input = in
	}
	return oErr
}

// parsePositiveID rejects anything that is not a positive integer.
func parsePositiveID(in string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(in), 10, 64)
	return id, err == nil && id > 0
}

// rowsOf boxes a typed slice for the printer.
func rowsOf[T any](rows []T) []any {
	out := make([]any, len(rows))
	for i := range rows {
		out[i] = rows[i]
	}
	return out
}

// invalidID is the inline error for a malformed id argument.
func invalidID(code, in, what, hint string) *output.Error {
	return &output.Error{
		Err:    code,
		Detail: fmt.Sprintf("%q is not a numeric %s id", in, what),
		Hint:   hint,
		Input:  in,
		Code:   output.ExitGeneral,
	}
}
