package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/auth"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// TrackingLinkCmd groups job-post tracking link commands. A link is
// addressed by job post id (from job posts), not by job.
type TrackingLinkCmd struct {
	Sources TrackingLinkSourcesCmd `cmd:"" help:"Sources a tracking link can be minted for (the modal's source list)."`
	Create  TrackingLinkCreateCmd  `cmd:"" help:"Mint (or recover) the short tracking link for a job post and source. Writes to Greenhouse."`
}

// TrackingLinkSourcesCmd lists the source options of one job post's "Get a
// Tracking Link" modal.
type TrackingLinkSourcesCmd struct {
	Post string `arg:"" name:"post" help:"Job post id (job_post_id from 'job posts')."`
}

// Run reads the modal fragment and emits one row per source option.
func (c *TrackingLinkSourcesCmd) Run(cli *CLI) error {
	in := c.Post
	post, err := parseJobPostID(in)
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

	sources, err := fetchTrackingLinkSources(ctx, client, in, post)
	if err != nil {
		oErr := cli.ClassifyError(err)
		_ = p.PrintMeta(output.Meta{Error: oErr.Err})
		return oErr
	}
	for _, row := range greenhouse.NewTrackingLinkSourceRows(in, post, sources) {
		if err := p.PrintItem(row, "input", "job_post_id", "source_id", "name", "group"); err != nil {
			return err
		}
	}
	return p.PrintMeta(output.Meta{})
}

// fetchTrackingLinkSources reads GET /sourcing/tracking_links/new for one
// post (an HTML fragment requested with the XHR headers) and parses its
// source select. An unknown post answers the HTML error page with a 500
// (live 2026-11-04), so exactly a 500 or a 404 is job_post_not_found;
// every other failure, including a retryable status whose budget ran
// out, keeps its own code. A fragment that is not the form for this post
// is a ParseError.
func fetchTrackingLinkSources(ctx context.Context, client *api.Client, in string, post int64) ([]greenhouse.TrackingLinkSource, error) {
	path := greenhouse.TrackingLinkModalPath(post)
	resp, err := client.Get(ctx, path, api.ModeJSON)
	if err != nil {
		var nf *api.NotFoundError
		var he *api.HTTPError
		if errors.As(err, &nf) || (errors.As(err, &he) && he.Status == http.StatusInternalServerError) {
			return nil, jobPostNotFound(in, trackingLinkModalEndpoint)
		}
		return nil, err
	}
	if resp.Status/100 != 2 {
		return nil, &api.HTTPError{Status: resp.Status, Endpoint: trackingLinkModalEndpoint}
	}
	return greenhouse.ParseTrackingLinkModal(resp.Body, post)
}

// parseJobPostID rejects anything that is not a positive integer before it
// reaches the network.
func parseJobPostID(in string) (int64, error) {
	id, ok := parsePositiveID(in)
	if !ok {
		return 0, invalidID("invalid_job_post_id", in, "job post", "Pass a job post id from 'greenhouse job posts <job>' (the job_post_id field).")
	}
	return id, nil
}

// jobPostNotFound is the error for a 404 on a job-post-scoped endpoint.
func jobPostNotFound(in, endpoint string) *output.Error {
	return &output.Error{
		Err:      "job_post_not_found",
		Detail:   fmt.Sprintf("No job post '%s' visible to this user", in),
		Hint:     "Check the id against 'greenhouse job posts <job>' (the job_post_id field).",
		Input:    in,
		Endpoint: endpoint,
		Code:     output.ExitGeneral,
	}
}

// TrackingLinkCreateCmd mints (or recovers) the short tracking link for
// one job post and source. The CLI's second write.
type TrackingLinkCreateCmd struct {
	Post   string `arg:"" name:"post" help:"Job post id (job_post_id from 'job posts')."`
	Source string `required:"" help:"Source id (source_id from 'tracking-link sources')."`
	Credit string `help:"User id to credit, or 'me'. Default: nobody."`
}

// Run validates the flags, preflights the modal (which also resolves the
// source name), fetches the CSRF token, and POSTs the form. The endpoint is
// idempotent per (post, user, source), so retries need no separate check
// and write_outcome_unknown is recovered by rerunning the same command.
func (c *TrackingLinkCreateCmd) Run(cli *CLI) error {
	sourceID, ok := parsePositiveID(c.Source)
	if !ok {
		return InvalidFlags(fmt.Sprintf("--source %q is not a numeric source id", c.Source), "Pass a source_id from 'greenhouse tracking-link sources <post>'.")
	}
	var credit *int64
	switch c.Credit {
	case "", "me":
	default:
		id, ok := parsePositiveID(c.Credit)
		if !ok {
			return InvalidFlags(fmt.Sprintf("--credit %q is not a numeric user id or 'me'", c.Credit), "Pass --credit me, a numeric Greenhouse user id, or drop it so nobody is credited.")
		}
		credit = &id
	}
	in := c.Post
	post, err := parseJobPostID(in)
	if err != nil {
		return err
	}
	if c.Credit == "me" {
		uid, err := cli.sessionUserID()
		if err != nil {
			return err
		}
		if uid == 0 {
			return &output.Error{
				Err:    "identity_unavailable",
				Detail: "The session comes from " + auth.EnvCookie + ", which carries no user id, so --credit me cannot be resolved",
				Hint:   "Pass --credit <user_id> (from 'greenhouse auth status' with a stored session), or run 'greenhouse auth login --chrome'.",
				Input:  in,
				Code:   output.ExitGeneral,
			}
		}
		credit = &uid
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

	sources, err := fetchTrackingLinkSources(ctx, client, in, post)
	if err != nil {
		return fail(err)
	}
	var source *greenhouse.TrackingLinkSource
	for i := range sources {
		if sources[i].ID == sourceID {
			source = &sources[i]
			break
		}
	}
	if source == nil {
		return fail(&output.Error{
			Err:      "source_not_found",
			Detail:   fmt.Sprintf("Source '%s' is not offered for job post '%s'", c.Source, in),
			Hint:     fmt.Sprintf("List the sources with 'greenhouse tracking-link sources %s' and pass one of its source_id values.", in),
			Input:    in,
			Endpoint: trackingLinkModalEndpoint,
			Code:     output.ExitGeneral,
		})
	}

	rerun := rerunCommand(post, sourceID, c.Credit)
	var resp greenhouse.TrackingLinkResponse
	if err := client.PostForm(ctx, greenhouse.TrackingLinkCreatePath, greenhouse.TrackingLinkForm(post, sourceID, credit), &resp); err != nil {
		return fail(classifyTrackingLinkPostError(in, err, rerun))
	}
	if resp.Status != "success" {
		return fail(trackingLinkOutcomeUnknown(in, "the server answered 2xx with a status other than success", rerun))
	}
	token, err := greenhouse.TrackingLinkToken(resp.URL)
	if err != nil {
		return fail(trackingLinkOutcomeUnknown(in, "the server answered 2xx but "+err.Error(), rerun))
	}
	row := greenhouse.TrackingLinkRow{
		Input: in, JobPostID: post, SourceID: sourceID, Source: source.Name,
		CreditedUserID: credit, Token: token, URL: resp.URL,
	}
	if err := p.PrintItem(row, "input", "job_post_id", "source_id", "source", "credited_user_id", "token", "url"); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

// rerunCommand is the invocation to rerun, as the write_outcome_unknown
// hint names it: the same triple recovers the same link. Built from the
// parsed ids so the hint is canonical whatever spelling was passed; the
// credit keeps "me", which resolves to the same user.
func rerunCommand(post, sourceID int64, credit string) string {
	line := fmt.Sprintf("greenhouse tracking-link create %d --source %d", post, sourceID)
	switch credit {
	case "":
	case "me":
		line += " --credit me"
	default:
		id, _ := parsePositiveID(credit)
		line += fmt.Sprintf(" --credit %d", id)
	}
	return line
}

// trackingLinkModalEndpoint is the modal path without its query, as errors
// name it.
const trackingLinkModalEndpoint = "/sourcing/tracking_links/new"

// classifyTrackingLinkPostError maps a failed POST. Definitive outcomes
// keep their code: nothing was sent (NotSentError), 401 and the sign-in
// redirect (not_authed), 403 (forbidden), or any other 4xx (http_error),
// including 404, which the preflight has already ruled out as
// job_post_not_found. Everything else leaves the outcome open and is
// write_outcome_unknown: a 5xx whether or not the retry budget ran out, a
// 429 budget, a connection or read failure, a 2xx whose body is not JSON,
// a non-sign-in redirect, or a cancelled or expired context.
func classifyTrackingLinkPostError(in string, err error, rerun string) error {
	var notSent *api.NotSentError
	if errors.As(err, &notSent) {
		return err
	}
	var nf *api.NotFoundError
	if errors.As(err, &nf) {
		return &api.HTTPError{Status: 404, Endpoint: nf.Endpoint, Detail: "the post or source was rejected after the preflight accepted it"}
	}
	var ae *api.AuthError
	var fe *api.ForbiddenError
	var he *api.HTTPError
	if errors.As(err, &ae) || errors.As(err, &fe) || (errors.As(err, &he) && he.Status >= 400 && he.Status < 500) {
		return err
	}
	return trackingLinkOutcomeUnknown(in, "The tracking link POST failed and whether it landed is unknown: "+err.Error(), rerun)
}

func trackingLinkOutcomeUnknown(in, detail, rerun string) *output.Error {
	return &output.Error{
		Err:      "write_outcome_unknown",
		Detail:   detail,
		Hint:     "Rerun the same command, '" + rerun + "': the endpoint is idempotent per post, source, and credited user and answers the existing link.",
		Input:    in,
		Endpoint: greenhouse.TrackingLinkCreatePath,
		Code:     output.ExitGeneral,
	}
}
