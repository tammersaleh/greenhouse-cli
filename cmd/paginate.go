package cmd

import (
	"context"
	"strconv"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// page is one fetched page: its rows and whether another page may follow.
type page struct {
	rows    []any
	hasMore bool
}

// pageFunc fetches page n (1-based). It must not print.
type pageFunc func(ctx context.Context, n int) (page, error)

// parseCursor reads a page-number cursor. Empty means page 1.
func parseCursor(cursor string) (int, error) {
	if cursor == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 1 {
		return 0, InvalidFlags("--cursor must be a page number from a previous trailer's next_cursor", "Drop --cursor, or pass the next_cursor value verbatim.")
	}
	return n, nil
}

// streamPages drives a page-numbered list: fetch, emit, repeat while --all
// and the page reports more. It always ends stdout with a trailer; on
// failure the trailer names the error and the page that never arrived.
func streamPages(ctx context.Context, cli *CLI, p *output.Printer, first int, all bool, fetch pageFunc, lead ...string) error {
	for n := first; ; n++ {
		pg, err := fetch(ctx, n)
		if err != nil {
			oErr := cli.ClassifyError(err)
			_ = p.PrintMeta(output.Meta{HasMore: true, NextCursor: strconv.Itoa(n), Error: oErr.Err})
			return oErr
		}
		for _, row := range pg.rows {
			if err := p.PrintItem(row, lead...); err != nil {
				return err
			}
		}
		if !pg.hasMore {
			return p.PrintMeta(output.Meta{})
		}
		if !all {
			return p.PrintMeta(output.Meta{HasMore: true, NextCursor: strconv.Itoa(n + 1)})
		}
	}
}

// collectPages walks every page from the first and returns the rows. It
// never prints; the caller owns the trailer.
func collectPages(ctx context.Context, fetch pageFunc) ([]any, error) {
	var rows []any
	for n := 1; ; n++ {
		pg, err := fetch(ctx, n)
		if err != nil {
			return nil, err
		}
		rows = append(rows, pg.rows...)
		if !pg.hasMore {
			return rows, nil
		}
	}
}
