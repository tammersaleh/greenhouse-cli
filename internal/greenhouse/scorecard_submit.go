package greenhouse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Interview scorecard form shapes. The page props were read live on
// 2026-11-30 with GETs. The request body comes from the JS bundle
// (3009-456cd83898ef526f.js) and has not been verified with a live POST.

// InterviewKitPageClass is the react-rails component of the guide page.
const InterviewKitPageClass = "InterviewKitsShow.InterviewKitPage"

// InterviewKitPath is the guide page of one interview kit for one
// application: the scorecard form. The guide id is the interview's
// interview_kit_id.
func InterviewKitPath(kitID, personID, appID int64) string {
	return fmt.Sprintf("/guides/%d/people/%d?application_id=%d", kitID, personID, appID)
}

// ScorecardSubmitPath is the only submitPath scorecard submit accepts: the
// create path of a new scorecard for these ids. The edit page serves
// /scorecards/<id> instead.
func ScorecardSubmitPath(kitID, personID, appID int64) string {
	return fmt.Sprintf("/guides/%d/people/%d/scorecards?application_id=%d", kitID, personID, appID)
}

// ScorecardRatings lists the scorecard submit rating names. The ids are not
// here: they come from the page's ratings map on every run.
var ScorecardRatings = []string{"strong_no", "no", "mixed", "yes", "strong_yes"}

// scorecardRatingAliases maps accepted input spellings to their name.
// neutral is the form's own key for the UI's "Mixed". definitely_not is the
// review bundle's name for strong_no.
var scorecardRatingAliases = map[string]string{"neutral": "mixed", "definitely_not": "strong_no"}

// ScorecardRatingName resolves a rating name or alias to its name.
func ScorecardRatingName(in string) (string, bool) {
	for _, r := range ScorecardRatings {
		if r == in {
			return r, true
		}
	}
	name, ok := scorecardRatingAliases[in]
	return name, ok
}

// ratingPageKey is the key a rating name has in the page's ratings map.
func ratingPageKey(name string) string {
	if name == "mixed" {
		return "neutral"
	}
	return name
}

// InterviewKitPage is the part of the InterviewKitsShow.InterviewKitPage
// props scorecard submit reads. The props also carry the candidate's phone,
// email, address, and attachment URLs under sidebar, so only these four
// keys are decoded and nothing else may ever be added without checking what
// it holds.
type InterviewKitPage struct {
	Scorecard    *KitScorecard   `json:"scorecard"`
	Ratings      map[string]*int `json:"ratings"`
	CurrentUser  *kitUser        `json:"currentUser"`
	LastAutosave json.RawMessage `json:"lastAutosave"`
}

type kitUser struct {
	ID *int64 `json:"id"`
}

// KitScorecard is the form state. Values the CLI only tests for presence
// stay raw so an unexpected type is draft evidence, not a decode failure.
type KitScorecard struct {
	SubmitPath                string             `json:"submitPath"`
	InterviewedAt             json.RawMessage    `json:"interviewedAt"`
	CandidateRatingID         json.RawMessage    `json:"candidateRatingId"`
	Notes                     json.RawMessage    `json:"notes"`
	PrivateNotes              json.RawMessage    `json:"privateNotes"`
	PublicNotes               json.RawMessage    `json:"publicNotes"`
	ScorecardQuestionAnswers  []kitQuestion      `json:"scorecardQuestionAnswers"`
	CandidateAttributesByType []kitAttributeType `json:"candidateAttributesByType"`
}

// kitQuestion is one scorecardQuestionAnswers[] entry. Its shape is
// unverified (no job with questions has been read), so only the type is
// decoded and an entry without one counts as answerable.
type kitQuestion struct {
	ScorecardQuestion struct {
		AnswerType string `json:"answerType"`
	} `json:"scorecardQuestion"`
}

type kitAttributeType struct {
	Attributes []kitAttribute `json:"attributes"`
}

// kitAttribute is one attribute of the form. ID is null on a new form and
// numeric once a scorecard exists.
type kitAttribute struct {
	ID                             *int64          `json:"id"`
	HiringPlanCandidateAttributeID *int64          `json:"hiring_plan_candidate_attribute_id"`
	CandidateAttributeRatingID     json.RawMessage `json:"candidate_attribute_rating_id"`
	Note                           json.RawMessage `json:"note"`
	RequireNote                    bool            `json:"require_note"`
}

// ParseInterviewKitPage reads the form from the guide page. A page without
// the component, or props without scorecard, ratings, or a positive
// currentUser.id, is a ParseError. The error never quotes the props.
func ParseInterviewKitPage(body []byte) (*InterviewKitPage, error) {
	raw, err := ReactProps(body, InterviewKitPageClass)
	if err != nil {
		return nil, err
	}
	var p InterviewKitPage
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &ParseError{What: InterviewKitPageClass + " props are not the shape read during discovery"}
	}
	switch {
	case p.Scorecard == nil:
		return nil, &ParseError{What: InterviewKitPageClass + " props lack scorecard"}
	case p.Ratings == nil:
		return nil, &ParseError{What: InterviewKitPageClass + " props lack ratings"}
	case p.CurrentUser == nil || p.CurrentUser.ID == nil || *p.CurrentUser.ID <= 0:
		return nil, &ParseError{What: InterviewKitPageClass + " props lack currentUser.id"}
	}
	return &p, nil
}

// UserID is the session user, currentUser.id.
func (p *InterviewKitPage) UserID() int64 { return *p.CurrentUser.ID }

// RatingID is the candidate_rating_id the page's ratings map gives a rating
// name. False when the map lacks the key or maps it to null.
func (p *InterviewKitPage) RatingID(name string) (int, bool) {
	id := p.Ratings[ratingPageKey(name)]
	if id == nil {
		return 0, false
	}
	return *id, true
}

// RatingName maps a candidate_rating_id back to its rating name through the
// same page map.
func (p *InterviewKitPage) RatingName(id int) (string, bool) {
	for _, name := range ScorecardRatings {
		if got, ok := p.RatingID(name); ok && got == id {
			return name, true
		}
	}
	return "", false
}

func (p *InterviewKitPage) attributes() []kitAttribute {
	var out []kitAttribute
	for _, t := range p.Scorecard.CandidateAttributesByType {
		out = append(out, t.Attributes...)
	}
	return out
}

// NeedsFields says why the form needs more than a rating and notes, or ""
// when it does not: a question other than an instruction, or an attribute
// that requires a note. The reason never quotes the form.
func (p *InterviewKitPage) NeedsFields() string {
	for _, q := range p.Scorecard.ScorecardQuestionAnswers {
		if q.ScorecardQuestion.AnswerType != "instruction" {
			return "the scorecard has a question to answer"
		}
	}
	for _, a := range p.attributes() {
		if a.RequireNote {
			return "an attribute requires a note"
		}
	}
	return ""
}

// DraftEvidence says what on the page shows the form was already touched,
// or "" for an untouched form: lastAutosave set, or any form value
// populated. Question answers are not checked, because NeedsFields already
// refuses a form with an answerable question. The reason never quotes the
// form.
func (p *InterviewKitPage) DraftEvidence() string {
	if populated(p.LastAutosave) && string(bytes.TrimSpace(p.LastAutosave)) != "false" {
		return "the form has an autosaved draft"
	}
	sc := p.Scorecard
	switch {
	case populated(sc.CandidateRatingID):
		return "the form already holds a rating"
	case populated(sc.Notes):
		return "the form already holds notes"
	case populated(sc.PrivateNotes):
		return "the form already holds private notes"
	case populated(sc.PublicNotes):
		return "the form already holds public notes"
	}
	for _, a := range p.attributes() {
		if populated(a.CandidateAttributeRatingID) {
			return "the form already holds an attribute rating"
		}
		if populated(a.Note) {
			return "the form already holds an attribute note"
		}
	}
	return ""
}

// populated reports whether a raw JSON value holds something: anything but
// absent, null, or a blank string.
func populated(raw json.RawMessage) bool {
	v := bytes.TrimSpace(raw)
	if len(v) == 0 || string(v) == "null" {
		return false
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return strings.TrimSpace(s) != ""
	}
	return true
}

// ScorecardSubmit is a ready request: the path to POST and its body.
type ScorecardSubmit struct {
	Path string
	Body ScorecardSubmitBody
}

// ScorecardSubmitBody is the POST body, as the bundle's submit builds it.
// Draft is the string "false" (autosave sends "true").
type ScorecardSubmitBody struct {
	Draft     string                   `json:"draft"`
	Scorecard ScorecardSubmitScorecard `json:"scorecard"`
}

// ScorecardSubmitScorecard is the scorecard object of the body. The private
// and public notes are always null and the question answers always empty:
// the command refuses a form that needs them.
type ScorecardSubmitScorecard struct {
	InterviewerID        int64                               `json:"interviewer_id"`
	InterviewedAt        string                              `json:"interviewed_at"`
	Notes                string                              `json:"notes"`
	NotesWithTags        string                              `json:"notes_with_tags"`
	PrivateNotes         *string                             `json:"private_notes"`
	PrivateNotesWithTags *string                             `json:"private_notes_with_tags"`
	PublicNotes          *string                             `json:"public_notes"`
	PublicNotesWithTags  *string                             `json:"public_notes_with_tags"`
	CandidateRatingID    int                                 `json:"candidate_rating_id"`
	QuestionAnswers      map[string]struct{}                 `json:"scorecard_question_answers_attributes"`
	Attributes           map[string]ScorecardSubmitAttribute `json:"scorecard_candidate_attributes_attributes"`
}

// ScorecardSubmitAttribute is one attribute, sent unrated.
type ScorecardSubmitAttribute struct {
	ID                             *int64 `json:"id"`
	HiringPlanCandidateAttributeID *int64 `json:"hiring_plan_candidate_attribute_id"`
	CandidateAttributeRatingID     *int   `json:"candidate_attribute_rating_id"`
	Note                           string `json:"note"`
}

// SubmitRequest builds the POST for these ids. today is the local date
// (YYYY-MM-DD) sent as interviewed_at when the page's interviewedAt is
// null. A ParseError when submitPath is not exactly the create path for the
// ids, an attribute has no usable key, two attributes share one, or
// interviewedAt is not a string starting with a date.
func (p *InterviewKitPage) SubmitRequest(kitID, personID, appID int64, ratingID int, notes, today string) (*ScorecardSubmit, error) {
	want := ScorecardSubmitPath(kitID, personID, appID)
	if p.Scorecard.SubmitPath != want {
		return nil, &ParseError{What: "scorecard.submitPath is not " + want}
	}
	at, err := interviewedDate(p.Scorecard.InterviewedAt, today)
	if err != nil {
		return nil, err
	}
	attrs := map[string]ScorecardSubmitAttribute{}
	for _, a := range p.attributes() {
		key := a.ID
		if key == nil {
			key = a.HiringPlanCandidateAttributeID
		}
		if key == nil {
			return nil, &ParseError{What: "a scorecard attribute has neither id nor hiring_plan_candidate_attribute_id"}
		}
		k := strconv.FormatInt(*key, 10)
		if _, dup := attrs[k]; dup {
			return nil, &ParseError{What: "two scorecard attributes share the key " + k}
		}
		attrs[k] = ScorecardSubmitAttribute{ID: a.ID, HiringPlanCandidateAttributeID: a.HiringPlanCandidateAttributeID}
	}
	return &ScorecardSubmit{Path: p.Scorecard.SubmitPath, Body: ScorecardSubmitBody{
		Draft: "false",
		Scorecard: ScorecardSubmitScorecard{
			InterviewerID: p.UserID(), InterviewedAt: at,
			Notes: notes, NotesWithTags: notes, CandidateRatingID: ratingID,
			QuestionAnswers: map[string]struct{}{}, Attributes: attrs,
		},
	}}, nil
}

// interviewedDate is the YYYY-MM-DD the form sends: the date part of
// interviewedAt as written (no timezone conversion), or today when it is
// null or absent.
func interviewedDate(raw json.RawMessage, today string) (string, error) {
	v := bytes.TrimSpace(raw)
	if len(v) == 0 || string(v) == "null" {
		return today, nil
	}
	var s string
	if json.Unmarshal(v, &s) != nil || len(s) < len(time.DateOnly) {
		return "", &ParseError{What: "scorecard.interviewedAt is not a date string"}
	}
	date := s[:len(time.DateOnly)]
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", &ParseError{What: "scorecard.interviewedAt does not start with a YYYY-MM-DD date"}
	}
	return date, nil
}

// ScorecardSubmitRow is the one row scorecard submit prints.
type ScorecardSubmitRow struct {
	Input         string `json:"input"`
	ApplicationID int64  `json:"application_id"`
	PersonID      int64  `json:"person_id"`
	InterviewID   int64  `json:"interview_id"`
	ScorecardID   int64  `json:"scorecard_id"`
	Rating        string `json:"rating"`
	Notes         string `json:"notes"`
	SubmittedAt   string `json:"submitted_at"`
}

// NewScorecardSubmitRow builds the row from the scorecard the server
// stored, as redesign/scorecards serves it. Rating is the stored
// candidate_rating_id named through the page's ratings map. Notes is the
// plain text of the stored notes.
func NewScorecardSubmitRow(input string, appID, personID, interviewID int64, sc *Scorecard, page *InterviewKitPage) (ScorecardSubmitRow, error) {
	if sc.CandidateRatingID == nil {
		return ScorecardSubmitRow{}, &ParseError{What: fmt.Sprintf("scorecard %d lacks candidate_rating_id", sc.ID)}
	}
	rating, ok := page.RatingName(*sc.CandidateRatingID)
	if !ok {
		return ScorecardSubmitRow{}, &ParseError{What: fmt.Sprintf("scorecard %d has candidate_rating_id %d, which the form's ratings do not name", sc.ID, *sc.CandidateRatingID)}
	}
	return ScorecardSubmitRow{
		Input: input, ApplicationID: appID, PersonID: personID, InterviewID: interviewID,
		ScorecardID: sc.ID, Rating: rating, Notes: BodyText(sc.Notes), SubmittedAt: sc.UpdatedAt,
	}, nil
}
