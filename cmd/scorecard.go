package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// ScorecardCmd groups interview scorecard commands.
type ScorecardCmd struct {
	Submit ScorecardSubmitCmd `cmd:"" help:"Submit your scorecard for one interview: a rating and notes. Writes to Greenhouse."`
}

// ScorecardSubmitCmd submits the session user's scorecard for one
// interview. The CLI's third write.
type ScorecardSubmitCmd struct {
	Application string `arg:"" name:"app" help:"Application id."`
	Interview   string `required:"" help:"Interview id (interview_id from 'application interviews')."`
	Rating      string `required:"" help:"strong_no, no, mixed, yes, or strong_yes (neutral is an alias of mixed, definitely_not of strong_no)."`
	NotesFile   string `required:"" name:"notes-file" help:"File holding the notes, or - for stdin."`
}

// scorecardRatingHint lists the accepted --rating values.
var scorecardRatingHint = "Use --rating " + strings.Join(greenhouse.ScorecardRatings, ", ") + " (neutral is an alias of mixed, definitely_not of strong_no)."

// submitTarget is the interview being written to and where to re-read it.
type submitTarget struct {
	in          string
	app, person int64
	interviewID int64
	// stagePath is the stage_interviews_path of the interview's stage.
	stagePath string
}

// Run reads all local input, finds the interview, reads the form from the
// guide page, refuses anything but a blank rating-and-notes form, re-reads
// the interview, and POSTs once. The POST is never replayed: the endpoint
// is a create with no verified update semantics, so a replay after a lost
// response could add a second scorecard. The outcome is then read with
// GETs. Success needs the session user's scorecard on the interview to
// carry the requested rating. A POST the form definitively rejected, with
// no scorecard, is the POST's own error. Anything else, including a 5xx,
// throttling, or a transport error with no scorecard yet, is
// write_outcome_unknown.
func (c *ScorecardSubmitCmd) Run(cli *CLI) error {
	rating, ok := greenhouse.ScorecardRatingName(c.Rating)
	if !ok {
		return InvalidFlags(fmt.Sprintf("unknown --rating %q", c.Rating), scorecardRatingHint)
	}
	interviewID, ok := parsePositiveID(c.Interview)
	if !ok {
		return InvalidFlags(fmt.Sprintf("--interview %q is not a numeric interview id", c.Interview), "Pass an interview_id from 'greenhouse application interviews <app>'.")
	}
	in := c.Application
	app, err := parseApplicationID(in)
	if err != nil {
		return err
	}
	notes, err := c.readNotes(cli)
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
		if oErr.Input == "" {
			oErr.Input = in
		}
		_ = p.PrintMeta(output.Meta{Error: oErr.Err})
		return oErr
	}

	person, err := resolveApplication(ctx, client, in, app)
	if err != nil {
		return fail(err)
	}
	stages, err := fetchStageInterviews(ctx, client, app, person)
	if err != nil {
		return fail(submitNotFound(in, err))
	}
	t := submitTarget{in: in, app: app, person: person, interviewID: interviewID}
	var interview *greenhouse.StageInterview
	for _, st := range stages {
		if iv := findInterview(st.Interviews, interviewID); iv != nil {
			interview = iv
			// fetchStageInterviews already proved the path usable.
			t.stagePath, _ = greenhouse.ServerPath(st.Stage.StageInterviewsPath)
			break
		}
	}
	pages := cli.PageURL()
	if interview == nil {
		return fail(t.interviewNotFound())
	}
	if interview.InterviewKitID == nil {
		return fail(t.refusal("scorecard_form_unavailable",
			fmt.Sprintf("Interview '%d' has no interview kit, so there is no scorecard form the CLI can reach", interviewID),
			"Submit the scorecard in the browser from "+pages.Application(person, app)+"."))
	}
	kit := *interview.InterviewKitID
	formURL := pages.Scorecard(kit, person, app)

	guidePath := greenhouse.InterviewKitPath(kit, person, app)
	body, err := client.GetHTML(ctx, guidePath)
	if err != nil {
		return fail(err)
	}
	page, err := greenhouse.ParseInterviewKitPage(body)
	if err != nil {
		return fail(err)
	}
	me := page.UserID()
	if err := t.checkOwed(interview, me); err != nil {
		return fail(err)
	}
	if why := page.NeedsFields(); why != "" {
		return fail(t.refusal("scorecard_needs_fields",
			"The scorecard form needs more than a rating and notes: "+why,
			"Submit the scorecard in the browser at "+formURL+"."))
	}
	if why := page.DraftEvidence(); why != "" {
		return fail(t.refusal("scorecard_draft_exists",
			"The scorecard form is not blank: "+why,
			"Finish or clear the draft in the browser at "+formURL+"."))
	}
	ratingID, ok := page.RatingID(rating)
	if !ok {
		return fail(&greenhouse.ParseError{What: fmt.Sprintf("the form's ratings map has no id for %q", rating)})
	}
	req, err := page.SubmitRequest(kit, person, app, ratingID, notes, cli.today())
	if err != nil {
		return fail(err)
	}

	// Last look before the write: someone, or this user in a browser, may
	// have submitted since the first read.
	current, err := t.readInterview(ctx, client)
	if err != nil {
		return fail(err)
	}
	if current == nil {
		return fail(t.interviewNotFound())
	}
	if err := t.checkOwed(current, me); err != nil {
		return fail(err)
	}

	var raw json.RawMessage
	postErr := client.PostJSONOnce(ctx, req.Path, req.Body, &raw)
	var notSent *api.NotSentError
	var authErr *api.AuthError
	if errors.As(postErr, &notSent) || errors.As(postErr, &authErr) {
		// The POST never reached the form: nothing to look for.
		return fail(postErr)
	}
	accepted, postErr := classifySubmitPost(t, req.Path, formURL, raw, postErr)

	sc, err := t.readOutcome(ctx, client, me)
	if err != nil {
		return fail(t.outcomeUnknown(req.Path, "The scorecard POST was sent and the follow-up read could not establish whether it landed"))
	}
	switch {
	case sc == nil && !accepted:
		return fail(t.postFailed(req.Path, postErr))
	case sc == nil:
		return fail(t.outcomeUnknown(req.Path, "The scorecard POST was answered 2xx but no scorecard of yours is on the interview"))
	case sc.CandidateRatingID == nil || *sc.CandidateRatingID != ratingID:
		return fail(t.outcomeUnknown(req.Path, fmt.Sprintf("Scorecard %d is on the interview but does not carry the requested rating", sc.ID)))
	}
	row, err := greenhouse.NewScorecardSubmitRow(in, app, person, interviewID, sc, page)
	if err != nil {
		return fail(err)
	}
	if err := p.PrintItem(row, "input", "application_id", "person_id", "interview_id", "scorecard_id", "rating"); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

// readNotes reads the whole notes file (stdin for "-") before any request.
// Trailing line breaks are dropped and the rest is sent verbatim. Notes
// that are empty or only whitespace are invalid_flags.
func (c *ScorecardSubmitCmd) readNotes(cli *CLI) (string, error) {
	var raw []byte
	var err error
	if c.NotesFile == "-" {
		raw, err = io.ReadAll(cli.Stdin())
	} else {
		raw, err = os.ReadFile(c.NotesFile)
	}
	if err != nil {
		return "", InvalidFlags("cannot read --notes-file: "+err.Error(), "Pass --notes-file a readable file, or - to read the notes from stdin.")
	}
	if !utf8.Valid(raw) {
		return "", InvalidFlags("the notes are not valid UTF-8", "Save the notes as UTF-8 text. Sending them as they are would replace the invalid bytes.")
	}
	notes := strings.TrimRight(string(raw), "\r\n")
	if strings.TrimSpace(notes) == "" {
		return "", InvalidFlags("the notes are empty", "Write the scorecard notes to the file (or stdin) first. A scorecard without notes is not submitted.")
	}
	return notes, nil
}

// today is the local date, what the form sends as interviewed_at when the
// page has none.
func (c *CLI) today() string {
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	return now().Format(time.DateOnly)
}

func findInterview(ivs []greenhouse.StageInterview, id int64) *greenhouse.StageInterview {
	for i := range ivs {
		if ivs[i].ID != nil && *ivs[i].ID == id {
			return &ivs[i]
		}
	}
	return nil
}

// submitNotFound maps a 404 on the stages or stage interviews to
// application_not_found, as every application command does.
func submitNotFound(in string, err error) error {
	var nf *api.NotFoundError
	if errors.As(err, &nf) {
		return applicationNotFound(in, nf.Endpoint)
	}
	return err
}

// readInterview re-reads the target's stage and returns the interview, nil
// when the stage no longer lists it.
func (t submitTarget) readInterview(ctx context.Context, client *api.Client) (*greenhouse.StageInterview, error) {
	var ivs []greenhouse.StageInterview
	if err := client.GetJSON(ctx, t.stagePath, &ivs); err != nil {
		return nil, submitNotFound(t.in, err)
	}
	return findInterview(ivs, t.interviewID), nil
}

// checkOwed refuses unless the session user is an interviewer on the
// interview with no scorecard yet.
func (t submitTarget) checkOwed(iv *greenhouse.StageInterview, me int64) error {
	found := false
	for _, p := range iv.Interviewers {
		if p.UserID != me {
			continue
		}
		found = true
		if p.Scorecard != nil {
			return t.refusal("scorecard_exists",
				fmt.Sprintf("You already have scorecard %d on interview '%d'", p.Scorecard.ID, t.interviewID),
				fmt.Sprintf("Read it with 'greenhouse application scorecards %d'. Editing a submitted scorecard is not a command.", t.app))
		}
	}
	if !found {
		return t.refusal("not_interviewer",
			fmt.Sprintf("The session user is not an interviewer on interview '%d'", t.interviewID),
			fmt.Sprintf("List the interviewers with 'greenhouse application interviews %d'.", t.app))
	}
	return nil
}

// readOutcome is the post-write read: the session user's scorecard on the
// interview as redesign/scorecards serves it, or nil when the interviewer
// entry carries none. An interview or interviewer entry that is gone, or a
// scorecard id the scorecards payload does not list, is an error: the
// outcome cannot be established.
func (t submitTarget) readOutcome(ctx context.Context, client *api.Client, me int64) (*greenhouse.Scorecard, error) {
	iv, err := t.readInterview(ctx, client)
	if err != nil {
		return nil, err
	}
	if iv == nil {
		return nil, errors.New("the interview is no longer listed")
	}
	var id *int64
	found := false
	for _, p := range iv.Interviewers {
		if p.UserID != me {
			continue
		}
		found = true
		if p.Scorecard != nil {
			id = &p.Scorecard.ID
		}
	}
	if !found {
		return nil, errors.New("the session user is no longer an interviewer")
	}
	if id == nil {
		return nil, nil
	}
	var resp greenhouse.ScorecardsResponse
	if err := client.GetJSON(ctx, greenhouse.RedesignPath(t.person, t.app, "scorecards"), &resp); err != nil {
		return nil, err
	}
	if resp.Scorecards != nil {
		for i := range *resp.Scorecards {
			if (*resp.Scorecards)[i].ID == *id {
				return &(*resp.Scorecards)[i], nil
			}
		}
	}
	return nil, fmt.Errorf("scorecard %d is not in the scorecards payload", *id)
}

// classifySubmitPost reduces the POST's answer to "accepted" (a 2xx that
// does not say status error, JSON or not) or the error to report when no
// scorecard turns up. The response body is read for status only and never
// quoted: it may echo the notes.
func classifySubmitPost(t submitTarget, endpoint, formURL string, raw json.RawMessage, postErr error) (bool, error) {
	var pe *api.ParseError
	if errors.As(postErr, &pe) {
		// A 2xx whose body is not JSON: accepted, shape unknown.
		return true, nil
	}
	var nf *api.NotFoundError
	if errors.As(postErr, &nf) {
		return false, &api.HTTPError{Status: 404, Endpoint: nf.Endpoint, Detail: "the submit path was rejected after the form served it"}
	}
	if postErr != nil {
		return false, postErr
	}
	var resp struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &resp) == nil && resp.Status == "error" {
		return false, &output.Error{
			Err:      "scorecard_rejected",
			Detail:   "Greenhouse answered the scorecard POST with status error and no scorecard was created",
			Hint:     "Submit the scorecard in the browser at " + formURL + ", which shows what the form rejects.",
			Input:    t.in,
			Endpoint: api.EndpointOf(endpoint),
			Code:     output.ExitGeneral,
		}
	}
	return true, nil
}

// postFailed is the error of a POST that failed with no scorecard on the
// interview afterward. An answer that proves the form rejected the request
// keeps its own code: a 4xx (a 429 never arrives as an HTTPError), a 403,
// or scorecard_rejected. Anything else (a 5xx, throttling, a Cloudflare
// challenge, a transport error) is write_outcome_unknown: the outcome read
// ran at once, and a create that lands late would be doubled by a rerun.
func (t submitTarget) postFailed(endpoint string, postErr error) error {
	var oe *output.Error
	var fe *api.ForbiddenError
	var he *api.HTTPError
	if errors.As(postErr, &oe) || errors.As(postErr, &fe) || (errors.As(postErr, &he) && he.Status >= 400 && he.Status < 500) {
		return postErr
	}
	return t.outcomeUnknown(endpoint, "The scorecard POST was sent once and failed without proving the form rejected it, and no scorecard of yours is on the interview yet: "+postErr.Error())
}

func (t submitTarget) interviewNotFound() *output.Error {
	return t.refusal("interview_not_found",
		fmt.Sprintf("Application '%s' has no interview '%d'", t.in, t.interviewID),
		fmt.Sprintf("List the interviews with 'greenhouse application interviews %d' and pass an interview_id.", t.app))
}

func (t submitTarget) refusal(code, detail, hint string) *output.Error {
	return &output.Error{Err: code, Detail: detail, Hint: hint, Input: t.in, Code: output.ExitGeneral}
}

// outcomeUnknown is write_outcome_unknown. The detail never carries the
// cause's text: a read error names only paths, but nothing here needs it.
func (t submitTarget) outcomeUnknown(endpoint, detail string) *output.Error {
	return &output.Error{
		Err:      "write_outcome_unknown",
		Detail:   detail,
		Hint:     fmt.Sprintf("Run 'greenhouse application scorecards %d' and look for your scorecard. Never rerun this command before checking: the POST is a create.", t.app),
		Input:    t.in,
		Endpoint: api.EndpointOf(endpoint),
		Code:     output.ExitGeneral,
	}
}
