package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// TrackingLinkCmd groups job-post tracking link commands. A link is
// addressed by job post id (from job posts), not by job.
type TrackingLinkCmd struct {
	Sources TrackingLinkSourcesCmd `cmd:"" help:"Sources a tracking link can be minted for (the modal's source list)."`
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
// source select. A 404 is job_post_not_found; a fragment that is not the
// form for this post is a ParseError.
func fetchTrackingLinkSources(ctx context.Context, client *api.Client, in string, post int64) ([]greenhouse.TrackingLinkSource, error) {
	path := greenhouse.TrackingLinkModalPath(post)
	resp, err := client.Get(ctx, path, api.ModeJSON)
	if err != nil {
		var nf *api.NotFoundError
		if errors.As(err, &nf) {
			return nil, jobPostNotFound(in, nf.Endpoint)
		}
		return nil, err
	}
	if resp.Status/100 != 2 {
		endpoint, _, _ := strings.Cut(path, "?")
		return nil, &api.HTTPError{Status: resp.Status, Endpoint: endpoint}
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
