package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// ReviewCmd groups application review queue commands.
type ReviewCmd struct {
	List     ReviewListCmd     `cmd:"" help:"Applications waiting in a job's review queues."`
	Feedback ReviewFeedbackCmd `cmd:"" help:"Leave a quick rating (and notes) on an application in review. Writes to Greenhouse."`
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
		rows, err := fetchReviewQueue(ctx, client, jobID, s, cli.PageURL())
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

func fetchReviewQueue(ctx context.Context, client *api.Client, jobID int64, s greenhouse.ReviewableStage, pages greenhouse.PageURL) ([]greenhouse.ReviewRow, error) {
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
	return greenhouse.NewReviewRows(jobID, s.ReviewType, &props, pages)
}

// ReviewFeedbackCmd leaves the quick rating ("Leave feedback" on the review
// page) on one application. The CLI's only write.
type ReviewFeedbackCmd struct {
	Application string `arg:"" name:"app" help:"Application id."`
	Rating      string `required:"" help:"strong_no, no, yes, or strong_yes (definitely_not is an alias of strong_no)."`
	Notes       string `help:"Optional notes, sent verbatim."`
}

// Run preflights GET /applications/review/app_review/<app>, then POSTs the
// rating to submit_scorecard_feedback_path. Before each retry of the POST
// it re-reads the preflight endpoint; a current_scorecard that changed to
// the requested rating means the write landed and is the result. A POST
// whose outcome cannot be established is write_outcome_unknown.
func (c *ReviewFeedbackCmd) Run(cli *CLI) error {
	ratingID, ok := greenhouse.RatingID(c.Rating)
	if !ok {
		return InvalidFlags(fmt.Sprintf("unknown --rating %q", c.Rating), "Use --rating "+strings.Join(greenhouse.Ratings, ", ")+" (definitely_not is an alias of strong_no).")
	}
	in := c.Application
	app, err := parseApplicationID(in)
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
	fail := func(err error) error {
		oErr := cli.ClassifyError(err)
		_ = p.PrintMeta(output.Meta{Error: oErr.Err})
		return oErr
	}

	pre, err := fetchReviewApp(ctx, client, in, app)
	if err != nil {
		return fail(err)
	}
	postPath, err := greenhouse.ServerPath(pre.SubmitScorecardFeedbackPath)
	if err != nil {
		return fail(&greenhouse.ParseError{What: "app_review submit_scorecard_feedback_path " + err.Error()})
	}
	snapshot := pre.CurrentScorecard
	req := greenhouse.ScorecardFeedbackRequest{CandidateRatingID: ratingID, Notes: c.Notes, NotesWithTags: c.Notes}

	var landed *greenhouse.FeedbackScorecard
	var checkErr error
	check := func(ctx context.Context) (bool, error) {
		cur, err := fetchReviewApp(ctx, client, in, app)
		if err != nil {
			checkErr = err
			return false, err
		}
		if greenhouse.FeedbackLanded(snapshot, cur.CurrentScorecard, ratingID) {
			landed = cur.CurrentScorecard
			return true, nil
		}
		return false, nil
	}

	var resp greenhouse.ScorecardFeedbackResponse
	err = client.PostJSON(ctx, postPath, req, &resp, check)
	var sc *greenhouse.FeedbackScorecard
	switch {
	case err == nil:
		sc = resp.Scorecard
	case errors.Is(err, api.ErrAlreadyDone):
		sc = landed
	default:
		return fail(classifyFeedbackPostError(in, postPath, err, checkErr != nil))
	}
	row, err := greenhouse.NewReviewFeedbackRow(in, app, *pre.PersonID, sc)
	if err != nil {
		return fail(err)
	}
	if err := p.PrintItem(row, "input", "application_id", "person_id", "scorecard_id", "rating"); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

// fetchReviewApp reads the preflight endpoint. {"skip":true} without app is
// not_reviewable; a 404 or a non-retryable 4xx/5xx is application_not_found
// like the resolver; an app missing its id, person_id, or submit path, or
// naming another application, is a ParseError.
func fetchReviewApp(ctx context.Context, client *api.Client, in string, app int64) (*greenhouse.ReviewApp, error) {
	path := greenhouse.ReviewAppPath(app)
	var resp greenhouse.ReviewAppResponse
	if err := client.GetJSON(ctx, path, &resp); err != nil {
		var nf *api.NotFoundError
		var he *api.HTTPError
		if errors.As(err, &nf) || (errors.As(err, &he) && !api.RetryableStatus(he.Status)) {
			return nil, applicationNotFound(in, path)
		}
		return nil, err
	}
	if resp.App == nil {
		if resp.Skip {
			return nil, &output.Error{
				Err:      "not_reviewable",
				Detail:   fmt.Sprintf("Application '%s' is not in a reviewable stage, so quick feedback cannot be left on it", in),
				Hint:     fmt.Sprintf("Check its stage with 'greenhouse application stages %s'.", in),
				Input:    in,
				Endpoint: path,
				Code:     output.ExitGeneral,
			}
		}
		return nil, &greenhouse.ParseError{What: "app_review response has neither app nor skip"}
	}
	switch {
	case resp.App.ID == nil:
		return nil, &greenhouse.ParseError{What: "app_review app lacks id"}
	case *resp.App.ID != app:
		return nil, &greenhouse.ParseError{What: fmt.Sprintf("app_review app.id %d is not %d", *resp.App.ID, app)}
	case resp.App.PersonID == nil:
		return nil, &greenhouse.ParseError{What: "app_review app lacks person_id"}
	case resp.App.SubmitScorecardFeedbackPath == "":
		return nil, &greenhouse.ParseError{What: "app_review app lacks submit_scorecard_feedback_path"}
	}
	return resp.App, nil
}

// classifyFeedbackPostError maps a failed POST. Definitive outcomes keep
// their code: nothing was sent (NotSentError), 401 and the sign-in redirect
// (not_authed), 403 (forbidden), 404 (application_not_found), or any other
// 4xx (http_error). Everything else leaves the outcome open and is
// write_outcome_unknown: a 5xx whether or not the retry budget ran out, a
// 429 budget, a connection or read failure, a 2xx whose body is not JSON,
// a cancelled or expired context, or a failed idempotency check.
func classifyFeedbackPostError(in, endpoint string, err error, checkFailed bool) error {
	var notSent *api.NotSentError
	if !checkFailed && errors.As(err, &notSent) {
		return err
	}
	var nf *api.NotFoundError
	if errors.As(err, &nf) {
		return applicationNotFound(in, endpoint)
	}
	var ae *api.AuthError
	var fe *api.ForbiddenError
	var he *api.HTTPError
	definitive := errors.As(err, &ae) || errors.As(err, &fe) ||
		(errors.As(err, &he) && he.Status < 500)
	if !checkFailed && definitive {
		return err
	}
	detail := "The feedback POST failed and whether it landed is unknown: " + err.Error()
	if checkFailed {
		detail = "The feedback POST failed and the follow-up check could not establish whether it landed: " + err.Error()
	}
	return &output.Error{
		Err:      "write_outcome_unknown",
		Detail:   detail,
		Hint:     fmt.Sprintf("Run 'greenhouse application scorecards %s' and look for your quick-feedback scorecard before resubmitting.", in),
		Input:    in,
		Endpoint: endpoint,
		Code:     output.ExitGeneral,
	}
}
