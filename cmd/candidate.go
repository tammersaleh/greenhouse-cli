package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/tammersaleh/greenhouse-cli/internal/api"
	"github.com/tammersaleh/greenhouse-cli/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/internal/output"
)

// CandidateCmd groups candidate commands.
type CandidateCmd struct {
	List CandidateListCmd `cmd:"" help:"Candidates on a job, one server page (30 rows) per call."`
}

// CandidateListCmd lists the candidate table of one job.
type CandidateListCmd struct {
	Job    string `required:"" help:"Job (hiring plan) id."`
	Stage  string `help:"Stage display name as Greenhouse shows it (server-side filter)."`
	Status string `default:"active" enum:"active,rejected,hired" help:"Application status: active, rejected, hired."`
	Cursor string `help:"Page number to resume from (a previous trailer's next_cursor)."`
	All    bool   `help:"Walk every page."`
	Limit  *int   `help:"Not supported: Greenhouse renders fixed 30-row pages. Rejected with invalid_flags."`
}

// Run fetches one page of /plans/<job>/candidates, or every page with --all.
func (c *CandidateListCmd) Run(cli *CLI) error {
	if c.Limit != nil {
		return InvalidFlags("--limit is not supported by candidate list; Greenhouse renders fixed 30-row pages", "Drop --limit; use --all to walk every page or --cursor N to resume.")
	}
	first, err := parseCursor(c.Cursor)
	if err != nil {
		return err
	}
	jobID, err := parseJobID(c.Job)
	if err != nil {
		return err
	}
	statusID, ok := greenhouse.StageStatusIDs[c.Status]
	if !ok {
		return InvalidFlags(fmt.Sprintf("unknown --status %q", c.Status), "Use --status active, rejected, or hired.")
	}
	client, err := cli.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := cli.Context()
	defer cancel()
	return streamPages(ctx, cli, cli.NewPrinter(), first, c.All, candidatePages(client, c.Job, jobID, statusID, c.Stage), "job_id", "person_id", "application_id", "name")
}

// candidatePages fetches candidate table pages. has_more comes from the
// page's pagination links, never from the row count.
func candidatePages(client *api.Client, input string, jobID, statusID int64, stage string) pageFunc {
	return func(ctx context.Context, n int) (page, error) {
		body, err := client.GetHTML(ctx, greenhouse.CandidateListPath(jobID, statusID, stage, n))
		if err != nil {
			return page{}, jobNotFoundOr(input, err)
		}
		table, err := greenhouse.ParseCandidateTable(body)
		if err != nil {
			return page{}, err
		}
		rows := greenhouse.NewCandidateRows(jobID, table.Rows)
		pg := page{rows: make([]any, len(rows)), hasMore: greenhouse.HasPageAfter(table.Pages, n)}
		for i := range rows {
			pg.rows[i] = rows[i]
		}
		return pg, nil
	}
}

// jobNotFoundOr maps a 404 on a job-scoped endpoint to job_not_found and
// passes every other error through.
func jobNotFoundOr(input string, err error) error {
	var nf *api.NotFoundError
	if !errors.As(err, &nf) {
		return err
	}
	return &output.Error{
		Err:      "job_not_found",
		Detail:   fmt.Sprintf("No job '%s' visible to this user", input),
		Hint:     "Check the id against 'greenhouse job list --status all'.",
		Input:    input,
		Endpoint: nf.Endpoint,
		Code:     output.ExitGeneral,
	}
}
