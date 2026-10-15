package greenhouse

import (
	"fmt"
	"time"
)

// Quick-feedback (Hiring Manager Review "Leave feedback") shapes, read from
// the application_review bundle and the live preflight endpoint on
// 2026-10-14. This is the CLI's only write.

// ReviewAppPath is GET /applications/review/app_review/<app>: the preflight
// and idempotency-check endpoint. It answers {"skip":true} for an
// application outside a reviewable stage.
func ReviewAppPath(appID int64) string {
	return fmt.Sprintf("/applications/review/app_review/%d", appID)
}

// Ratings lists the quick-feedback rating names in candidate_rating_id
// order: index+1 is the id. These are the read-side names, what
// P/scorecards reports as overall_recommendation, so a caller can compare
// a review feedback row to an application scorecards row directly.
var Ratings = []string{"strong_no", "no", "yes", "strong_yes"}

// decisionKeys are Greenhouse's own names for the same ids: scorecard.ratings
// in the application_review bundle and decision.key on the quick-feedback
// scorecard (re-read from the bundle 2026-10-15). They differ from Ratings
// only at id 1.
var decisionKeys = []string{"definitely_not", "no", "yes", "strong_yes"}

// RatingAliases maps accepted input spellings that are not in Ratings to
// their candidate_rating_id. definitely_not was the emitted name through
// 1.x and stays accepted.
var RatingAliases = map[string]int{"definitely_not": 1}

// RatingID maps a rating name or alias to its candidate_rating_id.
func RatingID(name string) (int, bool) {
	for i, r := range Ratings {
		if r == name {
			return i + 1, true
		}
	}
	id, ok := RatingAliases[name]
	return id, ok
}

// DecisionKey is Greenhouse's decision.key for a candidate_rating_id, or ""
// outside the table. The CLI never emits it; the test fake renders it.
func DecisionKey(id int) string {
	if id < 1 || id > len(decisionKeys) {
		return ""
	}
	return decisionKeys[id-1]
}

// RatingName maps a candidate_rating_id back to its name.
func RatingName(id int) (string, bool) {
	if id < 1 || id > len(Ratings) {
		return "", false
	}
	return Ratings[id-1], true
}

// ReviewAppResponse is GET /applications/review/app_review/<app>. App is
// nil and Skip true outside a reviewable stage.
type ReviewAppResponse struct {
	App  *ReviewApp `json:"app"`
	Skip bool       `json:"skip"`
}

// ReviewApp is the app object of the preflight response. Pointers so an
// absent id is distinguishable from zero.
type ReviewApp struct {
	ID                          *int64             `json:"id"`
	PersonID                    *int64             `json:"person_id"`
	SubmitScorecardFeedbackPath string             `json:"submit_scorecard_feedback_path"`
	CurrentScorecard            *FeedbackScorecard `json:"current_scorecard"`
}

// FeedbackScorecard is the quick-feedback scorecard as the POST response
// and the preflight current_scorecard carry it (verified live 2026-10-14:
// {id, decision:{key,label}, body, raw_body, submitted_at, author,
// candidate_rating_id}). Only the emitted fields are decoded. RawBody is
// the notes as submitted; Body wraps them in markup. decision.key names the
// rating in the bundle vocabulary (DecisionKey), but the CLI maps
// candidate_rating_id through Ratings and ignores it.
type FeedbackScorecard struct {
	ID                *int64 `json:"id"`
	CandidateRatingID int    `json:"candidate_rating_id"`
	Body              string `json:"body"`
	RawBody           string `json:"raw_body"`
	SubmittedAt       string `json:"submitted_at"`
}

// NotesText is the scorecard's notes as plain text: raw_body, or the text
// of body when raw_body is empty or absent.
func (sc *FeedbackScorecard) NotesText() string {
	if sc.RawBody != "" {
		return sc.RawBody
	}
	return BodyText(sc.Body)
}

// ScorecardFeedbackRequest is the POST body of submit_scorecard_feedback.
// NotesWithTags is the textarea value with @-mention markup; the CLI sends
// it equal to Notes.
type ScorecardFeedbackRequest struct {
	CandidateRatingID int    `json:"candidate_rating_id"`
	Notes             string `json:"notes"`
	NotesWithTags     string `json:"notes_with_tags"`
}

// ScorecardFeedbackResponse is the POST response.
type ScorecardFeedbackResponse struct {
	Scorecard *FeedbackScorecard `json:"scorecard"`
}

// ReviewFeedbackRow is the one row review feedback prints.
type ReviewFeedbackRow struct {
	Input         string `json:"input"`
	ApplicationID int64  `json:"application_id"`
	PersonID      int64  `json:"person_id"`
	ScorecardID   int64  `json:"scorecard_id"`
	Rating        string `json:"rating"`
	Notes         string `json:"notes"`
	SubmittedAt   string `json:"submitted_at"`
}

// NewReviewFeedbackRow builds the row from the scorecard the server
// returned. A scorecard without an id or with a rating outside the table is
// a ParseError.
func NewReviewFeedbackRow(input string, appID, personID int64, sc *FeedbackScorecard) (ReviewFeedbackRow, error) {
	if sc == nil || sc.ID == nil {
		return ReviewFeedbackRow{}, &ParseError{What: "submit_scorecard_feedback response lacks scorecard.id"}
	}
	rating, ok := RatingName(sc.CandidateRatingID)
	if !ok {
		return ReviewFeedbackRow{}, &ParseError{What: fmt.Sprintf("scorecard %d has unknown candidate_rating_id %d", *sc.ID, sc.CandidateRatingID)}
	}
	return ReviewFeedbackRow{
		Input: input, ApplicationID: appID, PersonID: personID,
		ScorecardID: *sc.ID, Rating: rating, Notes: sc.NotesText(), SubmittedAt: sc.SubmittedAt,
	}, nil
}

// FeedbackLanded is the idempotency predicate: current is the scorecard
// the preflight endpoint shows now, snapshot the one it showed before the
// POST. The write landed when current exists with an id, carries the
// requested rating, and differs from the snapshot (snapshot absent, a
// different id, or a later submitted_at).
func FeedbackLanded(snapshot, current *FeedbackScorecard, ratingID int) bool {
	if current == nil || current.ID == nil || current.CandidateRatingID != ratingID {
		return false
	}
	if snapshot == nil || snapshot.ID == nil || *snapshot.ID != *current.ID {
		return true
	}
	return submittedLater(current.SubmittedAt, snapshot.SubmittedAt)
}

// submittedLater reports whether cur is strictly later than prev. Both are
// compared as RFC 3339 when they parse; otherwise any change counts.
func submittedLater(cur, prev string) bool {
	if cur == prev {
		return false
	}
	c, errC := time.Parse(time.RFC3339Nano, cur)
	p, errP := time.Parse(time.RFC3339Nano, prev)
	if errC != nil || errP != nil {
		return true
	}
	return c.After(p)
}
