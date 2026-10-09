package cmd

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tammersaleh/greenhouse-cli/internal/api"
	"github.com/tammersaleh/greenhouse-cli/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/internal/output"
)

// ReviewCmd groups application review queue commands.
type ReviewCmd struct {
	List ReviewListCmd `cmd:"" help:"Applications waiting in a job's review queues."`
}

// ReviewListCmd lists the review queue of one job.
type ReviewListCmd struct {
	Job   string `required:"" help:"Job (hiring plan) id."`
	Stage string `help:"Queue: application_review or hiring_manager_review. Default both."`
}

// Run maps --stage to reviewPath via pipeline_tasks.reviewableStages, then
// reads the ApplicationReview.Wrapper props of each queue page. Both queues
// share one trailer; a job with no matching queue yields zero rows.
func (c *ReviewListCmd) Run(cli *CLI) error {
	switch c.Stage {
	case "", "application_review", "hiring_manager_review":
	default:
		return InvalidFlags(fmt.Sprintf("unknown --stage %q", c.Stage), "Use --stage application_review or hiring_manager_review, or drop it for both.")
	}
	jobID, err := parseJobID(c.Job)
	if err != nil {
		return err
	}
	client, err := cli.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := cli.Context()
	defer cancel()
	p := cli.NewPrinter()

	var tasks greenhouse.PipelineTasksResponse
	if err := client.GetJSON(ctx, greenhouse.PipelineTasksPath(jobID), &tasks); err != nil {
		return c.fail(cli, p, jobNotFoundOr(c.Job, err))
	}
	for _, s := range tasks.ReviewableStages.Stages {
		if c.Stage != "" && s.ReviewType != c.Stage {
			continue
		}
		rows, err := fetchReviewQueue(ctx, client, jobID, s)
		if err != nil {
			return c.fail(cli, p, err)
		}
		for _, row := range rows {
			if err := p.PrintItem(row, "job_id", "review_type", "application_id"); err != nil {
				return err
			}
		}
	}
	return p.PrintMeta(output.Meta{})
}

func (c *ReviewListCmd) fail(cli *CLI, p *output.Printer, err error) error {
	oErr := cli.ClassifyError(err)
	_ = p.PrintMeta(output.Meta{Error: oErr.Err})
	return oErr
}

func fetchReviewQueue(ctx context.Context, client *api.Client, jobID int64, s greenhouse.ReviewableStage) ([]greenhouse.ReviewRow, error) {
	path, err := greenhouse.ReviewQueuePath(s.ReviewPath)
	if err != nil {
		return nil, &greenhouse.ParseError{What: fmt.Sprintf("pipeline_tasks %s %v", s.ReviewType, err)}
	}
	body, err := client.GetHTML(ctx, path)
	if err != nil {
		return nil, err
	}
	raw, err := greenhouse.ReactProps(body, greenhouse.ReviewWrapperClass)
	if err != nil {
		return nil, err
	}
	var props greenhouse.ReviewWrapperProps
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, &greenhouse.ParseError{What: greenhouse.ReviewWrapperClass + " props: " + err.Error()}
	}
	return greenhouse.NewReviewRows(jobID, s.ReviewType, &props)
}
