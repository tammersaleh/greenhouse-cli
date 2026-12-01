package greenhouse

import (
	"encoding/json"
	"errors"
	"html"
	"strings"
	"testing"
)

// kitPage wraps props JSON in a minimal page carrying the component.
func kitPage(props string) []byte {
	return []byte(`<html><body><div data-react-class="` + InterviewKitPageClass + `" data-react-props="` + html.EscapeString(props) + `"></div></body></html>`)
}

const kitRatings = `{"strong_no":1,"no":2,"neutral":5,"yes":3,"strong_yes":4,"no_decision":null}`

// kitProps builds props around a scorecard object and a lastAutosave value.
func kitProps(scorecard, lastAutosave string) string {
	return `{"sidebar":{"candidate":{"name":"Alice Adams"}},"scorecard":` + scorecard + `,"ratings":` + kitRatings + `,"lastAutosave":` + lastAutosave + `,"currentUser":{"id":77}}`
}

const kitSubmitPath = "/guides/3001/people/1001/scorecards?application_id=2001"

// kitScorecard is an untouched form with one unsaved attribute. extra is
// spliced in as further keys.
func kitScorecard(extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return `{"submitPath":"` + kitSubmitPath + `","interviewedAt":"2026-11-28T23:30:00.000-08:00","candidateRatingId":null,"notes":null,"privateNotes":null,"publicNotes":null,"scorecardQuestionAnswers":[],"candidateAttributesByType":[{"name":"Skills","attributes":[{"id":null,"name":"Systems design","candidate_attribute_rating_id":null,"note":null,"hiring_plan_candidate_attribute_id":9001,"require_note":false}]}]` + extra + `}`
}

func mustKit(t *testing.T, props string) *InterviewKitPage {
	t.Helper()
	p, err := ParseInterviewKitPage(kitPage(props))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScorecardPaths(t *testing.T) {
	if got := InterviewKitPath(3001, 1001, 2001); got != "/guides/3001/people/1001?application_id=2001" {
		t.Errorf("kit path %s", got)
	}
	if got := ScorecardSubmitPath(3001, 1001, 2001); got != kitSubmitPath {
		t.Errorf("submit path %s", got)
	}
}

func TestScorecardRatingName(t *testing.T) {
	for in, want := range map[string]string{
		"strong_no": "strong_no", "no": "no", "mixed": "mixed", "yes": "yes", "strong_yes": "strong_yes",
		"neutral": "mixed", "definitely_not": "strong_no",
	} {
		if got, ok := ScorecardRatingName(in); !ok || got != want {
			t.Errorf("%s -> %q %v, want %s", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "Yes", "maybe", "no_decision", "5"} {
		if _, ok := ScorecardRatingName(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseInterviewKitPageFixture(t *testing.T) {
	p, err := ParseInterviewKitPage(fixture(t, "interview_kit_ok.html"))
	if err != nil {
		t.Fatal(err)
	}
	if p.UserID() != 4321709006 {
		t.Errorf("user id %d", p.UserID())
	}
	if p.Scorecard.SubmitPath != kitSubmitPath {
		t.Errorf("submit path %q", p.Scorecard.SubmitPath)
	}
	for name, want := range map[string]int{"strong_no": 1, "no": 2, "mixed": 5, "yes": 3, "strong_yes": 4} {
		if id, ok := p.RatingID(name); !ok || id != want {
			t.Errorf("RatingID(%s) = %d %v, want %d", name, id, ok, want)
		}
		if got, ok := p.RatingName(want); !ok || got != name {
			t.Errorf("RatingName(%d) = %q %v, want %s", want, got, ok, name)
		}
	}
	if _, ok := p.RatingName(9); ok {
		t.Error("an id outside the page map has no name")
	}
	if got := p.NeedsFields(); got != "" {
		t.Errorf("needs fields: %s", got)
	}
	if got := p.DraftEvidence(); got != "" {
		t.Errorf("draft evidence: %s", got)
	}
	// Nothing the struct holds may carry the sidebar's contact data.
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"555 0100", "example.com", "Example Street", "person_attachments", "resume", "Example Corp"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("decoded page holds %q: %s", leak, b)
		}
	}
}

func TestParseInterviewKitPageErrors(t *testing.T) {
	tests := []struct {
		name string
		body []byte
	}{
		{"no component", fixture(t, "interview_kit_missing.html")},
		{"no scorecard", kitPage(`{"ratings":` + kitRatings + `,"currentUser":{"id":77}}`)},
		{"null scorecard", kitPage(`{"scorecard":null,"ratings":` + kitRatings + `,"currentUser":{"id":77}}`)},
		{"no ratings", kitPage(`{"scorecard":` + kitScorecard("") + `,"currentUser":{"id":77}}`)},
		{"no currentUser", kitPage(`{"scorecard":` + kitScorecard("") + `,"ratings":` + kitRatings + `}`)},
		{"currentUser without id", kitPage(`{"scorecard":` + kitScorecard("") + `,"ratings":` + kitRatings + `,"currentUser":{"name":"Alice Adams"}}`)},
		{"zero user id", kitPage(`{"scorecard":` + kitScorecard("") + `,"ratings":` + kitRatings + `,"currentUser":{"id":0}}`)},
		{"wrong type", kitPage(`{"scorecard":"Alice Adams","ratings":` + kitRatings + `,"currentUser":{"id":77}}`)},
		{"ratings wrong type", kitPage(`{"scorecard":` + kitScorecard("") + `,"ratings":{"yes":"Alice Adams"},"currentUser":{"id":77}}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseInterviewKitPage(tt.body)
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("got %v, want a ParseError", err)
			}
			if strings.Contains(err.Error(), "Alice") {
				t.Fatalf("error quotes the page: %v", err)
			}
		})
	}
}

func TestRatingIDMissingOrNull(t *testing.T) {
	p := mustKit(t, `{"scorecard":`+kitScorecard("")+`,"ratings":{"yes":3,"neutral":null},"currentUser":{"id":77}}`)
	if id, ok := p.RatingID("yes"); !ok || id != 3 {
		t.Errorf("yes: %d %v", id, ok)
	}
	for _, name := range []string{"mixed", "no", "bogus"} {
		if _, ok := p.RatingID(name); ok {
			t.Errorf("%s resolved against a map that lacks it", name)
		}
	}
}

func TestNeedsFields(t *testing.T) {
	tests := []struct {
		name  string
		extra string // replaces keys of the default scorecard
		want  bool
	}{
		{"instruction question only", `"scorecardQuestionAnswers":[{"id":null,"scorecardQuestion":{"id":1,"answerType":"instruction"}}]`, false},
		{"text question", `"scorecardQuestionAnswers":[{"scorecardQuestion":{"id":1,"answerType":"instruction"}},{"scorecardQuestion":{"id":2,"answerType":"text"}}]`, true},
		{"question without a type", `"scorecardQuestionAnswers":[{"id":4}]`, true},
		{"attribute requires a note", `"candidateAttributesByType":[{"attributes":[{"id":null,"hiring_plan_candidate_attribute_id":9001,"require_note":true}]}]`, true},
		{"no attributes", `"candidateAttributesByType":[]`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sc := `{"submitPath":"` + kitSubmitPath + `",` + tt.extra + `}`
			got := mustKit(t, kitProps(sc, "null")).NeedsFields()
			if (got != "") != tt.want {
				t.Fatalf("NeedsFields = %q, want refusal %v", got, tt.want)
			}
		})
	}
}

func TestDraftEvidence(t *testing.T) {
	attr := func(rating, note string) string {
		return `"candidateAttributesByType":[{"attributes":[{"id":null,"hiring_plan_candidate_attribute_id":9001,"candidate_attribute_rating_id":` + rating + `,"note":` + note + `}]}]`
	}
	base := `"submitPath":"` + kitSubmitPath + `"`
	tests := []struct {
		name         string
		scorecard    string
		lastAutosave string
		want         bool
	}{
		{"untouched", kitScorecard(""), "null", false},
		{"empty strings are not content", `{` + base + `,"notes":"","privateNotes":"","publicNotes":"  ",` + attr("null", `""`) + `}`, `""`, false},
		{"lastAutosave false", kitScorecard(""), "false", false},
		{"lastAutosave timestamp", kitScorecard(""), `"2026-11-30T10:00:00Z"`, true},
		{"lastAutosave number", kitScorecard(""), "1764500000", true},
		{"rating set", `{` + base + `,"candidateRatingId":2}`, "null", true},
		{"notes set", `{` + base + `,"notes":"Alice Adams was great"}`, "null", true},
		{"private notes set", `{` + base + `,"privateNotes":"x"}`, "null", true},
		{"public notes set", `{` + base + `,"publicNotes":"x"}`, "null", true},
		{"attribute rated", `{` + base + `,` + attr("3", "null") + `}`, "null", true},
		{"attribute note", `{` + base + `,` + attr("null", `"Alice Adams note"`) + `}`, "null", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mustKit(t, kitProps(tt.scorecard, tt.lastAutosave)).DraftEvidence()
			if (got != "") != tt.want {
				t.Fatalf("DraftEvidence = %q, want refusal %v", got, tt.want)
			}
			if strings.Contains(got, "Alice") {
				t.Fatalf("reason quotes the form: %s", got)
			}
		})
	}
}

func TestSubmitRequestBody(t *testing.T) {
	p, err := ParseInterviewKitPage(fixture(t, "interview_kit_ok.html"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := p.SubmitRequest(3001, 1001, 2001, 5, "Line one.\nLine \"two\".", "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if req.Path != kitSubmitPath {
		t.Errorf("path %s", req.Path)
	}
	got, err := json.Marshal(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"draft":"false","scorecard":{"interviewer_id":4321709006,"interviewed_at":"2026-11-28",` +
		`"notes":"Line one.\nLine \"two\".","notes_with_tags":"Line one.\nLine \"two\".",` +
		`"private_notes":null,"private_notes_with_tags":null,"public_notes":null,"public_notes_with_tags":null,` +
		`"candidate_rating_id":5,"scorecard_question_answers_attributes":{},` +
		`"scorecard_candidate_attributes_attributes":{` +
		`"7003":{"id":7003,"hiring_plan_candidate_attribute_id":9003,"candidate_attribute_rating_id":null,"note":""},` +
		`"9001":{"id":null,"hiring_plan_candidate_attribute_id":9001,"candidate_attribute_rating_id":null,"note":""},` +
		`"9002":{"id":null,"hiring_plan_candidate_attribute_id":9002,"candidate_attribute_rating_id":null,"note":""}}}}`
	if string(got) != want {
		t.Fatalf("body\n got %s\nwant %s", got, want)
	}
}

func TestSubmitRequestInterviewedAt(t *testing.T) {
	sc := func(at string) string {
		return `{"submitPath":"` + kitSubmitPath + `","interviewedAt":` + at + `,"candidateAttributesByType":[]}`
	}
	tests := []struct {
		name    string
		at      string
		want    string
		wantErr bool
	}{
		// The date as written: no conversion to UTC or local time.
		{"late evening with offset", `"2026-11-28T23:30:00.000-08:00"`, "2026-11-28", false},
		{"utc", `"2026-11-29T07:30:00Z"`, "2026-11-29", false},
		{"date only", `"2026-11-28"`, "2026-11-28", false},
		{"null uses today", `null`, "2026-12-01", false},
		{"absent uses today", ``, "2026-12-01", false},
		{"human date", `"November 28, 2026"`, "", true},
		{"impossible date", `"2026-13-40T00:00:00Z"`, "", true},
		{"empty string", `""`, "", true},
		{"number", `1764500000`, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := sc(tt.at)
			if tt.at == "" {
				s = `{"submitPath":"` + kitSubmitPath + `","candidateAttributesByType":[]}`
			}
			req, err := mustKit(t, kitProps(s, "null")).SubmitRequest(3001, 1001, 2001, 3, "n", "2026-12-01")
			if tt.wantErr {
				var pe *ParseError
				if !errors.As(err, &pe) {
					t.Fatalf("got %v, want a ParseError", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if req.Body.Scorecard.InterviewedAt != tt.want {
				t.Fatalf("interviewed_at %q, want %q", req.Body.Scorecard.InterviewedAt, tt.want)
			}
			// No attributes still marshals as an object, never null.
			b, _ := json.Marshal(req.Body)
			if !strings.Contains(string(b), `"scorecard_candidate_attributes_attributes":{}`) {
				t.Fatalf("body %s", b)
			}
		})
	}
}

func TestSubmitRequestRefusals(t *testing.T) {
	attrs := func(list string) string {
		return `{"submitPath":"` + kitSubmitPath + `","candidateAttributesByType":[{"attributes":[` + list + `]}]}`
	}
	tests := []struct {
		name      string
		scorecard string
	}{
		{"edit path", `{"submitPath":"/scorecards/8001","candidateAttributesByType":[]}`},
		{"other application", `{"submitPath":"/guides/3001/people/1001/scorecards?application_id=2002","candidateAttributesByType":[]}`},
		{"other person", `{"submitPath":"/guides/3001/people/1002/scorecards?application_id=2001","candidateAttributesByType":[]}`},
		{"other kit", `{"submitPath":"/guides/3002/people/1001/scorecards?application_id=2001","candidateAttributesByType":[]}`},
		{"absolute url", `{"submitPath":"https://evil.example.com` + kitSubmitPath + `","candidateAttributesByType":[]}`},
		{"extra query", `{"submitPath":"` + kitSubmitPath + `&draft=true","candidateAttributesByType":[]}`},
		{"empty", `{"submitPath":"","candidateAttributesByType":[]}`},
		{"attribute without ids", attrs(`{"id":null,"hiring_plan_candidate_attribute_id":null}`)},
		{"duplicate attribute key", attrs(`{"id":null,"hiring_plan_candidate_attribute_id":9001},{"id":9001,"hiring_plan_candidate_attribute_id":9002}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := mustKit(t, kitProps(tt.scorecard, "null")).SubmitRequest(3001, 1001, 2001, 3, "n", "2026-12-01")
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("got %v, want a ParseError", err)
			}
		})
	}
}

func TestNewScorecardSubmitRow(t *testing.T) {
	p := mustKit(t, kitProps(kitScorecard(""), "null"))
	five := 5
	sc := &Scorecard{ID: 8001, Notes: "<p>Line one.</p><p>Line &amp; two.</p>", UpdatedAt: "2026-11-30T10:00:00-08:00", CandidateRatingID: &five}
	row, err := NewScorecardSubmitRow("2001", 2001, 1001, 4001, sc, p)
	if err != nil {
		t.Fatal(err)
	}
	want := ScorecardSubmitRow{
		Input: "2001", ApplicationID: 2001, PersonID: 1001, InterviewID: 4001, ScorecardID: 8001,
		Rating: "mixed", Notes: "Line one.\nLine & two.", SubmittedAt: "2026-11-30T10:00:00-08:00",
	}
	if row != want {
		t.Fatalf("row %+v\nwant %+v", row, want)
	}
	nine := 9
	for name, bad := range map[string]*Scorecard{
		"no rating":      {ID: 8001},
		"unknown rating": {ID: 8001, CandidateRatingID: &nine},
	} {
		if _, err := NewScorecardSubmitRow("2001", 2001, 1001, 4001, bad, p); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
