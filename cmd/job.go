package cmd

import (
	"context"
	"fmt"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// JobCmd groups job (hiring plan) commands.
type JobCmd struct {
	List     JobListCmd     `cmd:"" help:"List jobs visible to the session."`
	Pipeline JobPipelineCmd `cmd:"" help:"Per-stage active counts for jobs."`
	Tasks    JobTasksCmd    `cmd:"" help:"Open task counts (reviews, decisions, interviews, forms) for jobs."`
	Posts    JobPostsCmd    `cmd:"" help:"Job posts (internal and external) with their job post ids."`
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
	return streamPages(ctx, cli, cli.NewPrinter(), first, c.All, jobPages(client, c.Status, cli.PageURL()), "id", "name")
}

// jobPages fetches /alljobs/list pages. Page 1 carries a trustworthy
// total_count; later pages have come back empty with a wrong one, so the
// walk stops on the first empty page, and on a page shorter than the one
// before it, and never trusts total_count after page 1.
func jobPages(client *api.Client, showing string, pages greenhouse.PageURL) pageFunc {
	prevLen := -1
	emitted := 0
	return func(ctx context.Context, n int) (page, error) {
		var resp greenhouse.JobListResponse
		if err := client.GetJSON(ctx, greenhouse.JobListPath(showing, n), &resp); err != nil {
			return page{}, err
		}
		pg := page{rows: make([]any, 0, len(resp.Jobs))}
		for _, j := range resp.Jobs {
			pg.rows = append(pg.rows, greenhouse.NewJobRow(j, pages))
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

// JobPostsCmd prints the Job Posts page of each job: one row per post.
type JobPostsCmd struct {
	Jobs []string `arg:"" name:"job" help:"Job (hiring plan) id."`
}

// Run reads /plans/<job>/jobapp and emits one row per tr.job-application.
func (c *JobPostsCmd) Run(cli *CLI) error {
	pages := cli.PageURL()
	return runJobInfo(cli, c.Jobs, func(ctx context.Context, client *api.Client, input string, jobID int64) ([]any, error) {
		body, err := client.GetHTML(ctx, greenhouse.JobPostsPath(jobID))
		if err != nil {
			return nil, err
		}
		posts, err := greenhouse.ParseJobPosts(body)
		if err != nil {
			return nil, err
		}
		return rowsOf(greenhouse.NewJobPostRows(input, jobID, posts, pages)), nil
	})
}

// jobFetch produces the rows for one job id.
type jobFetch func(ctx context.Context, client *api.Client, input string, jobID int64) ([]any, error)

// runJobInfo runs an info command over job ids: 404 is job_not_found and
// 403 is an inline forbidden row.
func runJobInfo(cli *CLI, inputs []string, fetch jobFetch) error {
	return runInfo(cli, inputs, infoSpec{
		parse: parseJobID,
		fetch: func(ctx context.Context, client *api.Client, in string, id int64) (infoResult, error) {
			rows, err := fetch(ctx, client, in, id)
			return infoResult{rows: rows}, err
		},
		notFound: func(in, endpoint string) *output.Error { return jobNotFound(in, endpoint) },
		lead:     []string{"input", "job_id"},
	})
}

// parseJobID rejects anything that is not a positive integer before it
// reaches the network.
func parseJobID(in string) (int64, error) {
	id, ok := parsePositiveID(in)
	if !ok {
		return 0, invalidID("invalid_job_id", in, "job", "Pass the hiring plan id from 'greenhouse job list' (the id field).")
	}
	return id, nil
}

// jobNotFound is the error for a 404 on a job-scoped endpoint.
func jobNotFound(in, endpoint string) *output.Error {
	return &output.Error{
		Err:      "job_not_found",
		Detail:   fmt.Sprintf("No job '%s' visible to this user", in),
		Hint:     "Check the id against 'greenhouse job list --status all'.",
		Input:    in,
		Endpoint: endpoint,
		Code:     output.ExitGeneral,
	}
}
