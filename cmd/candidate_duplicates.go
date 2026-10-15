package cmd

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// CandidateDuplicatesCmd finds people who applied more than once.
type CandidateDuplicatesCmd struct {
	Jobs        []string `name:"job" help:"Job (hiring plan) id to sweep; repeatable. Default: every open job."`
	Status      string   `default:"active" enum:"active,all" help:"Applications to sweep: active, or all (active, rejected, hired)."`
	CrossPerson bool     `help:"Also read Greenhouse's duplicate-person alert, one request per person."`
}

// duplicateLead is the key order of a duplicates row.
var duplicateLead = []string{"person_ids", "matches", "applications", "url"}

// Run sweeps candidate list pages for the jobs, prints one row per person
// holding several applications, then with --cross-person one row per pair
// of person records Greenhouse flags as the same human.
func (c *CandidateDuplicatesCmd) Run(cli *CLI) error {
	jobIDs := make([]int64, 0, len(c.Jobs))
	for _, in := range c.Jobs {
		id, err := parseJobID(in)
		if err != nil {
			return err
		}
		if !slices.Contains(jobIDs, id) {
			jobIDs = append(jobIDs, id)
		}
	}
	statuses := []int64{greenhouse.StageStatusIDs["active"]}
	if c.Status == "all" {
		statuses = append(statuses, greenhouse.StageStatusIDs["rejected"], greenhouse.StageStatusIDs["hired"])
	}
	client, err := cli.NewClient()
	if err != nil {
		return err
	}
	ctx, cancel := cli.Context()
	defer cancel()
	p := cli.NewPrinter()
	pages := cli.PageURL()
	// fail ends stdout with a trailer naming the error: whatever was printed
	// above it is incomplete.
	fail := func(err error) error {
		oErr := cli.ClassifyError(err)
		_ = p.PrintMeta(output.Meta{HasMore: true, Error: oErr.Err})
		return oErr
	}

	// The job list names the jobs; without --job it also picks them.
	showing := "open"
	if len(jobIDs) > 0 {
		showing = "all"
	}
	listed, err := collectPages(ctx, jobPages(client, showing, pages))
	if err != nil {
		return fail(err)
	}
	names := make(map[int64]string, len(listed))
	for _, r := range listed {
		j := r.(greenhouse.JobRow)
		names[j.ID] = j.Name
		if len(c.Jobs) == 0 {
			jobIDs = append(jobIDs, j.ID)
		}
	}

	var sweep greenhouse.Sweep
	for _, jobID := range jobIDs {
		input := strconv.FormatInt(jobID, 10)
		for _, statusID := range statuses {
			rows, err := collectPages(ctx, candidatePages(client, input, jobID, statusID, "", pages))
			if err != nil {
				return fail(err)
			}
			for _, r := range rows {
				sweep.Add(r.(greenhouse.CandidateRow), names[jobID])
			}
		}
	}
	for _, row := range sweep.SamePerson(pages) {
		if err := p.PrintItem(row, duplicateLead...); err != nil {
			return err
		}
	}

	errCount := 0
	if c.CrossPerson {
		reported := map[string]bool{}
		for _, pid := range sweep.Persons() {
			row, err := crossPerson(ctx, client, &sweep, pid, pages)
			if err != nil {
				oErr := cli.ClassifyError(err)
				if !personSkippable(oErr) {
					_ = p.PrintMeta(output.Meta{HasMore: true, ErrorCount: errCount, Error: oErr.Err})
					return oErr
				}
				errCount++
				item := oErr.AsItem()
				item["person_ids"] = []int64{pid}
				if err := p.PrintItem(item, "person_ids", "error"); err != nil {
					return err
				}
				continue
			}
			if row == nil {
				continue
			}
			key := pairKey(row.PersonIDs)
			if reported[key] {
				continue
			}
			reported[key] = true
			if err := p.PrintItem(row, duplicateLead...); err != nil {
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

// crossPerson reads one person's duplicate alert with their first swept
// application and, when Greenhouse flags a duplicate, the merge modal for
// the counterpart. Nil row means no alert.
func crossPerson(ctx context.Context, client *api.Client, sweep *greenhouse.Sweep, pid int64, pages greenhouse.PageURL) (*greenhouse.DuplicateRow, error) {
	app := sweep.FirstApplication(pid)
	var alerts greenhouse.AlertsResponse
	if err := client.GetJSON(ctx, greenhouse.AlertsPath(pid, app), &alerts); err != nil {
		return nil, err
	}
	dup, err := alerts.DuplicateAlert()
	if err != nil || dup == nil {
		return nil, err
	}
	var modal greenhouse.MergeModalResponse
	if err := client.GetJSON(ctx, greenhouse.MergeModalPath(pid, app), &modal); err != nil {
		return nil, err
	}
	ids, err := modal.Persons(pid)
	if err != nil {
		return nil, err
	}
	row := sweep.CrossPerson(ids, dup.Matches(), pages)
	return &row, nil
}

// personSkippable reports whether a cross-person failure is confined to one
// person (a private candidate's 403, a 404) and becomes an inline row
// instead of ending the run.
func personSkippable(e *output.Error) bool {
	return e.Code == output.ExitGeneral && (e.Err == "forbidden" || e.Err == "not_found")
}

// pairKey identifies a group of person ids regardless of which member's
// alert surfaced it.
func pairKey(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	return strings.Join(parts, ",")
}
