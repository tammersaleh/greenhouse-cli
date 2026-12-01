package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// ApplicationCmd groups application commands. Every subcommand takes
// application ids. All but documents resolve each to its person once and
// read the /redesign JSON endpoints with that pair; documents is keyed by
// application id alone.
type ApplicationCmd struct {
	Get        ApplicationGetCmd        `cmd:"" help:"Candidate and application detail."`
	Scorecards ApplicationScorecardsCmd `cmd:"" help:"Submitted scorecards."`
	Stages     ApplicationStagesCmd     `cmd:"" help:"Pipeline stages with entry and exit dates and open tasks."`
	Interviews ApplicationInterviewsCmd `cmd:"" help:"Interviews per stage with schedule and scorecard state."`
	Activity   ApplicationActivityCmd   `cmd:"" help:"Activity feed: notes, emails, stage moves."`
	Documents  ApplicationDocumentsCmd  `cmd:"" help:"Attached files (resume, cover letter); --out downloads them."`
}

// ApplicationGetCmd prints one row per application.
type ApplicationGetCmd struct {
	Applications []string `arg:"" name:"app" help:"Application id."`
}

// Run joins candidate_details, application_details, the profile header,
// and stages into one row.
func (c *ApplicationGetCmd) Run(cli *CLI) error {
	return runApplicationInfo(cli, c.Applications, func(ctx context.Context, client *api.Client, in string, app, person int64) (infoResult, error) {
		var cd greenhouse.CandidateDetails
		if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "candidate_details"), &cd); err != nil {
			return infoResult{}, err
		}
		var ad greenhouse.ApplicationDetails
		if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "application_details"), &ad); err != nil {
			return infoResult{}, err
		}
		var hd greenhouse.CandidateHeader
		if err := client.GetJSON(ctx, greenhouse.CandidateHeaderPath(person, app), &hd); err != nil {
			return infoResult{}, err
		}
		var st greenhouse.ApplicationStagesResponse
		if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "stages"), &st); err != nil {
			return infoResult{}, err
		}
		row, err := greenhouse.NewApplicationRow(in, app, person, &cd, &ad, &hd, &st, cli.PageURL())
		if err != nil {
			return infoResult{}, err
		}
		return infoResult{rows: []any{row}}, nil
	})
}

// ApplicationScorecardsCmd prints one row per submitted scorecard.
type ApplicationScorecardsCmd struct {
	Applications []string `arg:"" name:"app" help:"Application id."`
}

// Run reads redesign/scorecards, then joins each scorecard to its
// interviewer's user id through the stage interviews (the scorecards
// payload names interviewers but carries no id). The join is skipped when
// there are no scorecards. When it fails, the rows are still emitted with
// interviewer_id and is_mine null and the failure is reported for the
// input under its own code.
func (c *ApplicationScorecardsCmd) Run(cli *CLI) error {
	sessionUserID, err := cli.sessionUserID()
	if err != nil {
		return err
	}
	return runApplicationInfo(cli, c.Applications, func(ctx context.Context, client *api.Client, in string, app, person int64) (infoResult, error) {
		var resp greenhouse.ScorecardsResponse
		if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "scorecards"), &resp); err != nil {
			return infoResult{}, err
		}
		if resp.Scorecards == nil || len(*resp.Scorecards) == 0 {
			rows, err := greenhouse.NewScorecardRows(in, app, &resp, nil, sessionUserID)
			return infoResult{rows: rowsOf(rows)}, err
		}
		stages, joinErr := fetchStageInterviews(ctx, client, app, person)
		rows, err := greenhouse.NewScorecardRows(in, app, &resp, greenhouse.ScorecardOwners(stages), sessionUserID)
		if err != nil {
			return infoResult{}, err
		}
		return infoResult{rows: rowsOf(rows)}, joinErr
	})
}

// ApplicationStagesCmd prints one row per pipeline stage.
type ApplicationStagesCmd struct {
	Applications []string `arg:"" name:"app" help:"Application id."`
}

// Run reads redesign/stages.
func (c *ApplicationStagesCmd) Run(cli *CLI) error {
	return runApplicationInfo(cli, c.Applications, func(ctx context.Context, client *api.Client, in string, app, person int64) (infoResult, error) {
		var resp greenhouse.ApplicationStagesResponse
		if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "stages"), &resp); err != nil {
			return infoResult{}, err
		}
		rows, err := greenhouse.NewApplicationStageRows(in, app, &resp)
		return infoResult{rows: rowsOf(rows)}, err
	})
}

// ApplicationInterviewsCmd prints one row per interview, in stage order.
type ApplicationInterviewsCmd struct {
	Applications []string `arg:"" name:"app" help:"Application id."`
}

// Run reads redesign/stages, then each stage's stage_interviews_path. The
// stage tasks carry only names and scheduling paths; the per-stage endpoint
// has times, interviewers, and scorecard state.
func (c *ApplicationInterviewsCmd) Run(cli *CLI) error {
	return runApplicationInfo(cli, c.Applications, func(ctx context.Context, client *api.Client, in string, app, person int64) (infoResult, error) {
		stages, err := fetchStageInterviews(ctx, client, app, person)
		if err != nil {
			return infoResult{}, err
		}
		var rows []any
		pages := cli.PageURL()
		for _, st := range stages {
			rows = append(rows, rowsOf(greenhouse.NewInterviewRows(in, app, person, st.Stage, st.Interviews, pages))...)
		}
		return infoResult{rows: rows}, nil
	})
}

// fetchStageInterviews reads redesign/stages, then each stage's
// stage_interviews_path, in stage order: 1 + <stages> requests. A stages
// payload without applicationStages or a stage without a usable path is a
// ParseError.
func fetchStageInterviews(ctx context.Context, client *api.Client, app, person int64) ([]greenhouse.StageInterviews, error) {
	var resp greenhouse.ApplicationStagesResponse
	if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "stages"), &resp); err != nil {
		return nil, err
	}
	if resp.ApplicationStages == nil {
		return nil, &greenhouse.ParseError{What: "stages lacks applicationStages"}
	}
	out := make([]greenhouse.StageInterviews, 0, len(*resp.ApplicationStages))
	for _, stage := range *resp.ApplicationStages {
		path, err := greenhouse.ServerPath(stage.StageInterviewsPath)
		if err != nil {
			return nil, &greenhouse.ParseError{What: fmt.Sprintf("stage %d stage_interviews_path %v", stage.ID, err)}
		}
		var ivs []greenhouse.StageInterview
		if err := client.GetJSON(ctx, path, &ivs); err != nil {
			return nil, err
		}
		out = append(out, greenhouse.StageInterviews{Stage: stage, Interviews: ivs})
	}
	return out, nil
}

// ApplicationActivityCmd prints one row per activity feed entry.
type ApplicationActivityCmd struct {
	Applications []string `arg:"" name:"app" help:"Application id."`
}

// Run reads redesign/activity_feed. The feed's has_more flag surfaces on
// the trailer; no cursor is known, so nothing can resume it.
func (c *ApplicationActivityCmd) Run(cli *CLI) error {
	return runApplicationInfo(cli, c.Applications, func(ctx context.Context, client *api.Client, in string, app, person int64) (infoResult, error) {
		var resp greenhouse.ActivityFeedResponse
		if err := client.GetJSON(ctx, greenhouse.RedesignPath(person, app, "activity_feed"), &resp); err != nil {
			return infoResult{}, err
		}
		rows, err := greenhouse.NewActivityRows(in, app, &resp)
		return infoResult{rows: rowsOf(rows), hasMore: resp.HasMore}, err
	})
}

// applicationFetch produces the rows for one resolved application.
type applicationFetch func(ctx context.Context, client *api.Client, in string, app, person int64) (infoResult, error)

// runApplicationInfo resolves each id to its person once, then calls fetch.
// A 404 anywhere is application_not_found; 403 ends the run.
func runApplicationInfo(cli *CLI, inputs []string, fetch applicationFetch) error {
	return runInfo(cli, inputs, infoSpec{
		parse: parseApplicationID,
		fetch: func(ctx context.Context, client *api.Client, in string, app int64) (infoResult, error) {
			person, err := resolveApplication(ctx, client, in, app)
			if err != nil {
				return infoResult{}, err
			}
			return fetch(ctx, client, in, app, person)
		},
		notFound: applicationNotFound,
		fatal:    func(e *output.Error) bool { return e.Err == "forbidden" },
		lead:     []string{"input", "application_id"},
	})
}

// resolveApplication reads the person id from GET /applications/<app>,
// which answers 302 Location: /people/<person>?application_id=<app> for any
// application the user can see. Anything else is application_not_found:
// the live tenant answers 500, not 404, for an id that does not exist.
// Auth and forbidden errors pass through, as does an exhausted retry
// budget on 429/502/503/504, which says nothing about the application.
func resolveApplication(ctx context.Context, client *api.Client, in string, app int64) (int64, error) {
	path := greenhouse.ApplicationResolvePath(app)
	resp, err := client.Get(ctx, path, api.ModeHTML)
	if err != nil {
		var nf *api.NotFoundError
		var he *api.HTTPError
		if errors.As(err, &nf) || (errors.As(err, &he) && !api.RetryableStatus(he.Status)) {
			return 0, applicationNotFound(in, path)
		}
		return 0, err
	}
	if resp.Status/100 != 3 {
		return 0, applicationNotFound(in, path)
	}
	person, err := greenhouse.ParseApplicationRedirect(resp.Header.Get("Location"), app)
	if err != nil {
		return 0, applicationNotFound(in, path)
	}
	return person, nil
}

func parseApplicationID(in string) (int64, error) {
	id, ok := parsePositiveID(in)
	if !ok {
		return 0, invalidID("invalid_application_id", in, "application", "Pass the application_id from 'greenhouse candidate list' or 'greenhouse review list'.")
	}
	return id, nil
}

func applicationNotFound(in, endpoint string) *output.Error {
	return &output.Error{
		Err:      "application_not_found",
		Detail:   fmt.Sprintf("No application '%s' visible to this user", in),
		Hint:     "Check the id against 'greenhouse candidate list --job <id>'.",
		Input:    in,
		Endpoint: endpoint,
		Code:     output.ExitGeneral,
	}
}
