package greenhouse

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestRatingMapping(t *testing.T) {
	want := map[string]int{"strong_no": 1, "no": 2, "yes": 3, "strong_yes": 4}
	if len(Ratings) != len(want) {
		t.Fatalf("Ratings = %v", Ratings)
	}
	for name, id := range want {
		got, ok := RatingID(name)
		if !ok || got != id {
			t.Errorf("RatingID(%q) = %d %v, want %d", name, got, ok, id)
		}
		back, ok := RatingName(id)
		if !ok || back != name {
			t.Errorf("RatingName(%d) = %q %v, want %q", id, back, ok, name)
		}
	}
	// The bundle's name for id 1 stays accepted as input and never comes back out.
	if got, ok := RatingID("definitely_not"); !ok || got != 1 {
		t.Errorf("RatingID(definitely_not) = %d %v, want 1", got, ok)
	}
	if name, _ := RatingName(1); name != "strong_no" {
		t.Errorf("RatingName(1) = %q, want strong_no", name)
	}
	for _, bad := range []string{"", "Yes", "maybe", "1", "mixed", "Strong_No"} {
		if _, ok := RatingID(bad); ok {
			t.Errorf("RatingID(%q) accepted", bad)
		}
	}
	for _, bad := range []int{0, 5, -1} {
		if _, ok := RatingName(bad); ok {
			t.Errorf("RatingName(%d) accepted", bad)
		}
	}
}

func TestDecisionKeyIsBundleName(t *testing.T) {
	want := map[int]string{1: "definitely_not", 2: "no", 3: "yes", 4: "strong_yes"}
	for id, key := range want {
		if got := DecisionKey(id); got != key {
			t.Errorf("DecisionKey(%d) = %q, want %q", id, got, key)
		}
	}
	if got := DecisionKey(0); got != "" {
		t.Errorf("DecisionKey(0) = %q", got)
	}
}

func TestReviewAppPath(t *testing.T) {
	if got := ReviewAppPath(2001); got != "/applications/review/app_review/2001" {
		t.Fatal(got)
	}
}

func TestReviewAppResponseDecoding(t *testing.T) {
	var skip ReviewAppResponse
	if err := json.Unmarshal([]byte(`{"skip":true}`), &skip); err != nil || !skip.Skip || skip.App != nil {
		t.Fatalf("skip: %+v %v", skip, err)
	}
	var full ReviewAppResponse
	err := json.Unmarshal([]byte(`{"app":{"id":2001,"person_id":1001,"submit_scorecard_feedback_path":"/applications/review/app_review/2001/submit_scorecard_feedback","current_scorecard":null},"skip":false,"pending":false}`), &full)
	if err != nil || full.App == nil || *full.App.ID != 2001 || *full.App.PersonID != 1001 || full.App.CurrentScorecard != nil {
		t.Fatalf("full: %+v %v", full.App, err)
	}
	var withCard ReviewAppResponse
	err = json.Unmarshal([]byte(`{"app":{"id":2001,"person_id":1001,"current_scorecard":{"id":55,"decision":{"key":"yes","label":"Yes"},"body":"<p>Good fit for Example Corp.</p>","raw_body":"Good fit for Example Corp.","submitted_at":"2026-10-14T10:00:00-07:00","author":"Alice Adams","candidate_rating_id":3}}}`), &withCard)
	sc := withCard.App.CurrentScorecard
	if err != nil || sc == nil || *sc.ID != 55 || sc.CandidateRatingID != 3 || sc.RawBody != "Good fit for Example Corp." || sc.Body != "<p>Good fit for Example Corp.</p>" || sc.SubmittedAt != "2026-10-14T10:00:00-07:00" {
		t.Fatalf("with card: %+v %v", sc, err)
	}
}

func TestScorecardFeedbackRequestJSON(t *testing.T) {
	b, err := json.Marshal(ScorecardFeedbackRequest{CandidateRatingID: 4, Notes: "a \"b\"\n@c", NotesWithTags: "a \"b\"\n@c"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"candidate_rating_id":4,"notes":"a \"b\"\n@c","notes_with_tags":"a \"b\"\n@c"}`
	if string(b) != want {
		t.Fatalf("got %s\nwant %s", b, want)
	}
	// An empty notes field is still sent as "", never omitted.
	b, _ = json.Marshal(ScorecardFeedbackRequest{CandidateRatingID: 1})
	if string(b) != `{"candidate_rating_id":1,"notes":"","notes_with_tags":""}` {
		t.Fatalf("got %s", b)
	}
}

func TestNewReviewFeedbackRow(t *testing.T) {
	id := int64(55)
	// raw_body wins over body and passes through untouched, markup and all.
	row, err := NewReviewFeedbackRow("2001", 2001, 1001, &FeedbackScorecard{ID: &id, CandidateRatingID: 4, Body: "<p>body text</p>", RawBody: "raw <b> & wins", SubmittedAt: "2026-10-14T10:00:00-07:00"})
	if err != nil {
		t.Fatal(err)
	}
	want := ReviewFeedbackRow{Input: "2001", ApplicationID: 2001, PersonID: 1001, ScorecardID: 55, Rating: "strong_yes", Notes: "raw <b> & wins", SubmittedAt: "2026-10-14T10:00:00-07:00"}
	if row != want {
		t.Fatalf("got %+v\nwant %+v", row, want)
	}

	// notes comes from raw_body; without one it falls back to the body's text.
	for name, sc := range map[string]FeedbackScorecard{
		"empty raw_body": {ID: &id, CandidateRatingID: 2, Body: "<p>Line one</p><p>Line &amp; two</p>", RawBody: ""},
		"no raw_body":    {ID: &id, CandidateRatingID: 2, Body: "<p>Line one</p><p>Line &amp; two</p>"},
	} {
		row, err := NewReviewFeedbackRow("2001", 2001, 1001, &sc)
		if err != nil {
			t.Fatal(name, err)
		}
		if row.Notes != "Line one\nLine & two" {
			t.Errorf("%s: notes %q", name, row.Notes)
		}
	}
	row, err = NewReviewFeedbackRow("2001", 2001, 1001, &FeedbackScorecard{ID: &id, CandidateRatingID: 2})
	if err != nil || row.Notes != "" || row.SubmittedAt != "" {
		t.Fatalf("no notes at all: %+v %v", row, err)
	}

	var pe *ParseError
	for name, sc := range map[string]*FeedbackScorecard{
		"nil scorecard":  nil,
		"missing id":     {CandidateRatingID: 3},
		"unknown rating": {ID: &id, CandidateRatingID: 0},
	} {
		if _, err := NewReviewFeedbackRow("2001", 2001, 1001, sc); !errors.As(err, &pe) {
			t.Errorf("%s: got %v, want ParseError", name, err)
		}
	}
}

func TestFeedbackLanded(t *testing.T) {
	id55, id56 := int64(55), int64(56)
	early, late := "2026-10-14T10:00:00-07:00", "2026-10-14T10:00:01-07:00"
	tests := []struct {
		name     string
		snapshot *FeedbackScorecard
		current  *FeedbackScorecard
		rating   int
		want     bool
	}{
		{"no current", nil, nil, 3, false},
		{"current without id", nil, &FeedbackScorecard{CandidateRatingID: 3}, 3, false},
		{"snapshot nil, current matches", nil, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, 3, true},
		{"snapshot nil, rating differs", nil, &FeedbackScorecard{ID: &id55, CandidateRatingID: 2, SubmittedAt: early}, 3, false},
		{"new id", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, &FeedbackScorecard{ID: &id56, CandidateRatingID: 3, SubmittedAt: early}, 3, true},
		{"same id, later submission", &FeedbackScorecard{ID: &id55, CandidateRatingID: 2, SubmittedAt: early}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: late}, 3, true},
		{"same id, same submission", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, 3, false},
		{"same id, earlier submission", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: late}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, 3, false},
		{"same id, later submission, wrong rating", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 4, SubmittedAt: late}, 3, false},
		{"same instant, different offset", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: "2026-10-14T17:00:00Z"}, 3, false},
		{"later instant, different offset", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: early}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: "2026-10-14T17:00:00.001Z"}, 3, true},
		{"unparseable timestamps that changed", &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: "a"}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3, SubmittedAt: "b"}, 3, true},
		{"snapshot without id", &FeedbackScorecard{CandidateRatingID: 3}, &FeedbackScorecard{ID: &id55, CandidateRatingID: 3}, 3, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FeedbackLanded(tt.snapshot, tt.current, tt.rating); got != tt.want {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}
