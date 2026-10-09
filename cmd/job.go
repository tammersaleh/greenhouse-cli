package cmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/internal/api"
	"github.com/tammersaleh/greenhouse-cli/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/internal/output"
)

// JobCmd groups job (hiring plan) commands.
type JobCmd struct {
	List     JobListCmd     `cmd:"" help:"List jobs visible to the session."`
	Pipeline JobPipelineCmd `cmd:"" help:"Per-stage active counts for jobs."`
	Tasks    JobTasksCmd    `cmd:"" help:"Open task counts (reviews, decisions, interviews, forms) for jobs."`
}

// JobListCmd lists jobs by status.
type JobListCmd struct {
	Status string `default:"open" enum:"open,closed,all,draft" help:"Job status filter: open, closed, all, draft."`
	Cursor string `help:"Page number to resume from (a previous trailer's next_cursor)."`
	All    bool   `help:"Walk every page."`
	Limit  *int   `help:"Not supported: the endpoint has no page size. Rejected with invalid_flags."`
}

// Run fetches one page of /alljobs/list, or every page with --all.
func (c *JobListCmd) Run(cli *CLI) error {
	if c.Limit != nil {
		return InvalidFlags("--limit is not supported by job list; Greenhouse serves fixed pages", "Drop --limit; use --all to walk every page or --cursor N to resume.")
	}
	first, err := parseCursor(c.Cursor)
	if err != nil {
		return err
	}
	client, err := cli.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := cli.Context()
	defer cancel()
	return streamPages(ctx, cli, cli.NewPrinter(), first, c.All, jobPages(client, c.Status), "id", "name")
}

// jobPages fetches /alljobs/list pages. Page 1 carries a trustworthy
// total_count; later pages have come back empty with a wrong one, so the
// walk stops on the first empty page, and on a page shorter than the one
// before it, and never trusts total_count after page 1.
func jobPages(client *api.Client, showing string) pageFunc {
	prevLen := -1
	emitted := 0
	return func(ctx context.Context, n int) (page, error) {
		var resp greenhouse.JobListResponse
		if err := client.GetJSON(ctx, greenhouse.JobListPath(showing, n), &resp); err != nil {
			return page{}, err
		}
		pg := page{rows: make([]any, 0, len(resp.Jobs))}
		for _, j := range resp.Jobs {
			pg.rows = append(pg.rows, greenhouse.NewJobRow(j))
		}
		got := len(resp.Jobs)
		emitted += got
		switch {
		case got == 0:
			pg.hasMore = false
		case n == 1:
			pg.hasMore = emitted < resp.TotalCount
		case prevLen >= 0:
			pg.hasMore = got >= prevLen
		default:
			// Resumed mid-walk: no honest total and nothing to compare with.
			pg.hasMore = true
		}
		prevLen = got
		return pg, nil
	}
}

// JobPipelineCmd prints per-stage counts.
type JobPipelineCmd struct {
	Jobs []string `arg:"" name:"job" help:"Job (hiring plan) id."`
}

// Run emits one row per stage per job.
func (c *JobPipelineCmd) Run(cli *CLI) error {
	return runJobInfo(cli, c.Jobs, func(ctx context.Context, client *api.Client, input string, jobID int64) ([]any, error) {
		var resp greenhouse.StagesResponse
		if err := client.GetJSON(ctx, greenhouse.StagesForPipelinePath(jobID), &resp); err != nil {
			return nil, err
		}
		rows := greenhouse.NewStageRows(input, jobID, resp.Stages)
		out := make([]any, len(rows))
		for i := range rows {
			out[i] = rows[i]
		}
		return out, nil
	})
}

// JobTasksCmd prints the flattened task summary.
type JobTasksCmd struct {
	Jobs []string `arg:"" name:"job" help:"Job (hiring plan) id."`
}

// Run emits one row per job.
func (c *JobTasksCmd) Run(cli *CLI) error {
	return runJobInfo(cli, c.Jobs, func(ctx context.Context, client *api.Client, input string, jobID int64) ([]any, error) {
		var resp greenhouse.PipelineTasksResponse
		if err := client.GetJSON(ctx, greenhouse.PipelineTasksPath(jobID), &resp); err != nil {
			return nil, err
		}
		return []any{greenhouse.NewTasksRow(input, jobID, &resp)}, nil
	})
}

// jobFetch produces the rows for one job id.
type jobFetch func(ctx context.Context, client *api.Client, input string, jobID int64) ([]any, error)

// runJobInfo is the info-command loop: every input is attempted in order,
// recoverable failures (bad id, 404, 403) become inline rows and exit 1, and
// an auth, rate-limit, network, or timeout failure ends the run with a
// trailer that names it.
func runJobInfo(cli *CLI, inputs []string, fetch jobFetch) error {
	client, err := cli.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := cli.Context()
	defer cancel()
	p := cli.NewPrinter()
	errCount := 0
	for _, in := range inputs {
		rows, err := fetchJob(ctx, client, in, fetch)
		if err != nil {
			oErr := classifyJobError(cli, in, err)
			errCount++
			if oErr.Code != output.ExitGeneral || oErr.Err == "timeout" {
				_ = p.PrintMeta(output.Meta{ErrorCount: errCount, Error: oErr.Err})
				return oErr
			}
			if err := p.PrintItem(oErr.AsItem(), "input", "error"); err != nil {
				return err
			}
			continue
		}
		for _, row := range rows {
			if err := p.PrintItem(row, "input", "job_id"); err != nil {
				return err
			}
		}
	}
	if err := p.PrintMeta(output.Meta{ErrorCount: errCount}); err != nil {
		return err
	}
	if errCount > 0 {
		return &output.ExitError{Code: output.ExitGeneral}
	}
	return nil
}

func fetchJob(ctx context.Context, client *api.Client, in string, fetch jobFetch) ([]any, error) {
	jobID, err := parseJobID(in)
	if err != nil {
		return nil, err
	}
	return fetch(ctx, client, in, jobID)
}

// parseJobID rejects anything that is not a positive integer before it
// reaches the network.
func parseJobID(in string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(in), 10, 64)
	if err != nil || id <= 0 {
		return 0, &output.Error{
			Err:    "invalid_job_id",
			Detail: fmt.Sprintf("%q is not a numeric job id", in),
			Hint:   "Pass the hiring plan id from 'greenhouse job list' (the id field).",
			Input:  in,
			Code:   output.ExitGeneral,
		}
	}
	return id, nil
}

// classifyJobError maps a per-item failure to its output error, with 404 as
// job_not_found and input echoed on every recoverable error.
func classifyJobError(cli *CLI, in string, err error) *output.Error {
	var oErr *output.Error
	if asOutputError(err, &oErr) {
		return oErr
	}
	var nf *api.NotFoundError
	if errors.As(err, &nf) {
		return &output.Error{
			Err:      "job_not_found",
			Detail:   fmt.Sprintf("No job '%s' visible to this user", in),
			Hint:     "Check the id against 'greenhouse job list --status all'.",
			Input:    in,
			Endpoint: nf.Endpoint,
			Code:     output.ExitGeneral,
		}
	}
	oErr = cli.ClassifyError(err)
	if oErr.Code == output.ExitGeneral {
		oErr.Input = in
	}
	return oErr
}
