package cmd

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// Synthetic ids: application 2001 of person 1001, stage 5001 holding
// interview 4001 (kit 3001) and the kit-less interview 4002, and an empty
// stage 5002.
const (
	submitResolvePath    = "/applications/2001"
	submitStagesPath     = "/people/1001/applications/2001/redesign/stages"
	submitStagePath      = "/application_stages/5001/interviews/redesign"
	submitOtherStagePath = "/application_stages/5002/interviews/redesign"
	submitGuidePath      = "/guides/3001/people/1001"
	submitPostPath       = "/guides/3001/people/1001/scorecards"
	submitScorecardsPath = "/people/1001/applications/2001/redesign/scorecards"
	submitServedPath     = "/guides/3001/people/1001/scorecards?application_id=2001"
	submitNotes          = "Strong on systems design.\nWeak on \"ownership\" & follow-through."
	submitRatings        = `{"strong_no":1,"no":2,"neutral":5,"yes":3,"strong_yes":4,"no_decision":null}`
)

const submitStagesJSON = `{"applicationStages":[
{"id":5001,"hpis_id":7001,"name":"Onsite","is_current_stage":true,"order":1,"tasks":[],"stage_interviews_path":"` + submitStagePath + `"},
{"id":5002,"hpis_id":7002,"name":"Offer","is_current_stage":false,"order":2,"tasks":[],"stage_interviews_path":"` + submitOtherStagePath + `"}]}`

// submitInterviews renders stage 5001's interviews. mine is the session
// user's scorecard field on interview 4001 ("null" or `{"id":N}`), or ""
// to leave the session user off the interview.
func submitInterviews(mine string) string {
	me := ""
	if mine != "" {
		me = fmt.Sprintf(`,{"id":61,"display_name":"Alice Adams","user_id":%d,"interview_id":4001,"needs_scorecard":true,"scorecard":%s}`, testUserID, mine)
	}
	return `[{"id":4001,"name":"Technical Interview","status":"AWAITING_FEEDBACK","hiring_plan_interview_step_id":6001,"priority":0,"interview_kit_id":3001,
"interviewers":[{"id":60,"display_name":"Bob Brown","user_id":999,"interview_id":4001,"needs_scorecard":false,"scorecard":{"id":8000}}` + me + `]},
{"id":4002,"name":"Lunch","status":"COMPLETE","hiring_plan_interview_step_id":6002,"priority":1,"interview_kit_id":null,
"interviewers":[{"id":62,"display_name":"Alice Adams","user_id":` + fmt.Sprint(testUserID) + `,"interview_id":4002,"needs_scorecard":false,"scorecard":null}]}]`
}

// submitScorecard is a blank form with one unsaved attribute. extra is
// spliced in as further keys.
func submitScorecard(extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return `{"submitPath":"` + submitServedPath + `","interviewedAt":"2026-11-28T23:30:00.000-08:00","candidateRatingId":null,"notes":null,"privateNotes":null,"publicNotes":null,"scorecardQuestionAnswers":[],"candidateAttributesByType":[{"name":"Skills","attributes":[{"id":null,"name":"Systems design","candidate_attribute_rating_id":null,"note":null,"hiring_plan_candidate_attribute_id":9001,"require_note":false}]}]` + extra + `}`
}

// submitPage renders a guide page around a scorecard, a ratings map, and a
// lastAutosave value. The sidebar carries synthetic contact data the
// command must never surface.
func submitPage(scorecard, ratings, lastAutosave string) string {
	props := `{"sidebar":{"candidate":{"name":"Carol Chen","emailAddresses":[{"value":"carol.chen@example.com"}],"phoneNumbers":[{"value":"+1 555 0199"}]}},"scorecard":` + scorecard +
		`,"ratings":` + ratings + `,"lastAutosave":` + lastAutosave + fmt.Sprintf(`,"currentUser":{"id":%d,"name":"Alice Adams"}}`, testUserID)
	return `<!DOCTYPE html><html><body><div data-react-class="` + greenhouse.InterviewKitPageClass + `" data-react-props="` + html.EscapeString(props) + `"></div></body></html>`
}

// submitStored is redesign/scorecards holding scorecard 8001 with the given
// rating and the notes wrapped in markup, beside another interviewer's.
func submitStored(rating int, notes string) string {
	body := ""
	for _, line := range strings.Split(notes, "\n") {
		body += "<p>" + html.EscapeString(line) + "</p>"
	}
	b, _ := json.Marshal(map[string]any{"scorecards": []map[string]any{
		{"id": 8000, "notes": "<p>Other.</p>", "interview_name": "Technical Interview", "interviewer_name": "Bob Brown", "overall_recommendation": "yes", "candidate_rating_id": 3, "updated_at": "2026-11-29T09:00:00-08:00"},
		{"id": 8001, "notes": body, "interview_name": "Technical Interview", "interviewer_name": "Alice Adams", "overall_recommendation": "x", "candidate_rating_id": rating, "updated_at": "2026-11-30T10:00:01-08:00"},
	}})
	return string(b)
}

// submitScenario is what the fake serves. interviews answers the reads of
// stage 5001 in order (the first read, the re-read before the POST, the
// outcome read). The last one repeats.
type submitScenario struct {
	page       string
	interviews []http.HandlerFunc
	posts      []http.HandlerFunc
	scorecards http.HandlerFunc
}

const submitLanded = `{"id":8001}`

// landedScenario is the happy path: a blank form, the POST accepted, and
// scorecard 8001 stored with the given rating.
func landedScenario(rating int) submitScenario {
	return submitScenario{
		page: submitPage(submitScorecard(""), submitRatings, "null"),
		interviews: []http.HandlerFunc{
			jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews("null")),
			jsonResp(200, submitInterviews(submitLanded)),
		},
		posts:      []http.HandlerFunc{jsonResp(200, `{"status":"success","goto":"/people/1001?application_id=2001"}`)},
		scorecards: jsonResp(200, submitStored(rating, submitNotes)),
	}
}

func serveSubmit(f *fakeGreenhouse, sc submitScenario) {
	get := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if sessionOf(r) != "live-session" {
				signInResp()(w, r)
				return
			}
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			h(w, r)
		}
	}
	f.handle(submitResolvePath, get(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/people/1001?application_id=2001")
		w.WriteHeader(http.StatusFound)
	}))
	f.handle(submitStagesPath, get(jsonResp(200, submitStagesJSON)))
	f.handle(submitStagePath, get((&scripted{responses: sc.interviews}).ServeHTTP))
	f.handle(submitOtherStagePath, get(jsonResp(200, "[]")))
	f.handle(submitGuidePath, get(func(w http.ResponseWriter, r *http.Request) {
		// The form is addressed by application: any other query is a miss.
		if r.URL.RawQuery != "application_id=2001" || r.Header.Get("X-Requested-With") != "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, sc.page)
	}))
	if sc.scorecards != nil {
		f.handle(submitScorecardsPath, get(sc.scorecards))
	}
	posts := &scripted{responses: sc.posts}
	f.handle(submitPostPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RawQuery != "application_id=2001" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		posts.ServeHTTP(w, r)
	})
}

// notesFile writes notes to a temp file and returns its path.
func notesFile(t *testing.T, notes string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(p, []byte(notes), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// submitArgs is the canonical invocation with the given rating.
func submitArgs(t *testing.T, rating string) []string {
	return []string{"scorecard", "submit", "2001", "--interview", "4001", "--rating", rating, "--notes-file", notesFile(t, submitNotes+"\n")}
}

func submitSetup(t *testing.T, sc submitScenario) *fakeGreenhouse {
	t.Helper()
	path := isolate(t)
	f := newFakeGreenhouse(t)
	loggedIn(t, f, path, "live-session")
	serveSubmit(f, sc)
	return f
}

// submitBody is the exact POST body for the blank form, a rating id, and
// submitNotes.
func submitBody(ratingID int, interviewedAt string) string {
	notes, _ := json.Marshal(submitNotes)
	return fmt.Sprintf(`{"draft":"false","scorecard":{"interviewer_id":%d,"interviewed_at":"%s","notes":%s,"notes_with_tags":%s,`+
		`"private_notes":null,"private_notes_with_tags":null,"public_notes":null,"public_notes_with_tags":null,`+
		`"candidate_rating_id":%d,"scorecard_question_answers_attributes":{},`+
		`"scorecard_candidate_attributes_attributes":{"9001":{"id":null,"hiring_plan_candidate_attribute_id":9001,"candidate_attribute_rating_id":null,"note":""}}}}`,
		testUserID, interviewedAt, notes, notes, ratingID)
}

// wantFatal asserts a fatal error: the code, exit 1, and nothing on stdout
// but a trailer carrying the code.
func wantFatal(t *testing.T, rows []map[string]any, err error, code string) *output.Error {
	t.Helper()
	oErr := wantExit(t, err, output.ExitGeneral, code)
	if len(rows) != 1 || meta(t, rows)["error"] != code {
		t.Fatalf("want only a trailer carrying %s: %v", code, rows)
	}
	return oErr
}

func TestScorecardSubmitLocalInputValidatedBeforeNetwork(t *testing.T) {
	f := submitSetup(t, landedScenario(3))
	good := notesFile(t, submitNotes)
	missing := filepath.Join(t.TempDir(), "absent.txt")
	tests := []struct {
		name  string
		stdin string
		args  []string
		code  string
		hint  string
	}{
		{"unknown rating", "", []string{"2001", "--interview", "4001", "--rating", "maybe", "--notes-file", good}, "invalid_flags", "strong_no, no, mixed, yes, strong_yes"},
		{"no_decision is not a rating", "", []string{"2001", "--interview", "4001", "--rating", "no_decision", "--notes-file", good}, "invalid_flags", "mixed"},
		{"non-numeric interview", "", []string{"2001", "--interview", "abc", "--rating", "yes", "--notes-file", good}, "invalid_flags", "application interviews"},
		{"non-numeric application", "", []string{"abc", "--interview", "4001", "--rating", "yes", "--notes-file", good}, "invalid_application_id", ""},
		{"missing notes file", "", []string{"2001", "--interview", "4001", "--rating", "yes", "--notes-file", missing}, "invalid_flags", "--notes-file"},
		{"empty notes file", "", []string{"2001", "--interview", "4001", "--rating", "yes", "--notes-file", notesFile(t, "")}, "invalid_flags", "notes"},
		{"whitespace notes file", "", []string{"2001", "--interview", "4001", "--rating", "yes", "--notes-file", notesFile(t, " \n\t\n")}, "invalid_flags", "notes"},
		{"empty stdin", "", []string{"2001", "--interview", "4001", "--rating", "yes", "--notes-file", "-"}, "invalid_flags", "notes"},
		{"notes are not UTF-8", "caf\xe9 notes", []string{"2001", "--interview", "4001", "--rating", "yes", "--notes-file", "-"}, "invalid_flags", "UTF-8"},
		{"whitespace stdin", "\n\n", []string{"2001", "--interview", "4001", "--rating", "yes", "--notes-file", "-"}, "invalid_flags", "notes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, _, err := run(t, f, tt.stdin, append([]string{"scorecard", "submit"}, tt.args...)...)
			oErr := wantExit(t, err, output.ExitGeneral, tt.code)
			if !strings.Contains(oErr.Hint, tt.hint) {
				t.Fatalf("hint %q should mention %q", oErr.Hint, tt.hint)
			}
			if len(rows) != 0 {
				t.Fatalf("pre-flight errors print no trailer: %v", rows)
			}
		})
	}
	// Kong rejects a missing required flag and a second application.
	for _, args := range [][]string{
		{"2001", "--interview", "4001", "--rating", "yes"},
		{"2001", "--rating", "yes", "--notes-file", good},
		{"2001", "--interview", "4001", "--notes-file", good},
		{"2001", "2002", "--interview", "4001", "--rating", "yes", "--notes-file", good},
	} {
		if _, _, err := run(t, f, "", append([]string{"scorecard", "submit"}, args...)...); err == nil {
			t.Fatalf("%v: want a usage error", args)
		}
	}
	if len(f.seen()) != 0 {
		t.Fatalf("nothing may reach the network: %v", methodsOf(f.seen()))
	}
}

func TestScorecardSubmitHappyPath(t *testing.T) {
	f := submitSetup(t, landedScenario(3))
	rows, stderr, err := run(t, f, "", submitArgs(t, "yes")...)
	if err != nil {
		t.Fatalf("%v stderr=%s", err, stderr)
	}
	want := []string{
		"GET " + submitResolvePath, "GET " + submitStagesPath, "GET " + submitStagePath, "GET " + submitOtherStagePath,
		"GET " + submitGuidePath,
		"GET " + submitStagePath, "GET /dashboard", "POST " + submitPostPath,
		"GET " + submitStagePath, "GET " + submitScorecardsPath,
	}
	reqs := f.seen()
	if got := methodsOf(reqs); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("request order\n got %v\nwant %v", got, want)
	}
	posts := postsIn(reqs)
	if len(posts) != 1 {
		t.Fatalf("want exactly one POST, got %d", len(posts))
	}
	post := posts[0]
	for name, got := range map[string][2]string{
		"Content-Type":     {post.ContentType, "application/json"},
		"Accept":           {post.Accept, "application/json, text/javascript, */*; q=0.01"},
		"X-Requested-With": {post.XHR, "XMLHttpRequest"},
		"X-CSRF-Token":     {post.CSRFToken, testCSRFToken},
		"Cookie":           {post.Cookie, "_session_id=live-session"},
		"application_id":   {post.Query.Get("application_id"), "2001"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s = %q, want %q", name, got[0], got[1])
		}
	}
	// The trailing newline of the file is dropped. The rest is verbatim.
	// interviewed_at is the date as the page wrote it, not converted.
	if wantBody := submitBody(3, "2026-11-28"); post.Body != wantBody {
		t.Fatalf("body\n got %s\nwant %s", post.Body, wantBody)
	}
	if len(rows) != 2 {
		t.Fatalf("want one row and a trailer: %v", rows)
	}
	wantRow := map[string]any{
		"input": "2001", "application_id": float64(2001), "person_id": float64(1001), "interview_id": float64(4001),
		"scorecard_id": float64(8001), "rating": "yes", "notes": submitNotes, "submitted_at": "2026-11-30T10:00:01-08:00",
	}
	if fmt.Sprint(rows[0]) != fmt.Sprint(wantRow) {
		t.Fatalf("row\n got %v\nwant %v", rows[0], wantRow)
	}
	if m := meta(t, rows); m["has_more"] != false || m["error"] != nil {
		t.Fatalf("meta %v", m)
	}
}

// The rating id comes from the page's map, and the row names the stored id
// through the same map.
func TestScorecardSubmitRatingsComeFromThePage(t *testing.T) {
	tests := []struct {
		rating  string
		ratings string
		wantID  int
		wantRow string
	}{
		{"mixed", submitRatings, 5, "mixed"},
		{"neutral", submitRatings, 5, "mixed"},
		{"definitely_not", submitRatings, 1, "strong_no"},
		{"strong_yes", submitRatings, 4, "strong_yes"},
		// A tenant whose ids differ from every table in the CLI.
		{"no", `{"strong_no":11,"no":12,"neutral":15,"yes":13,"strong_yes":14,"no_decision":null}`, 12, "no"},
	}
	for _, tt := range tests {
		t.Run(tt.rating, func(t *testing.T) {
			sc := landedScenario(tt.wantID)
			sc.page = submitPage(submitScorecard(""), tt.ratings, "null")
			f := submitSetup(t, sc)
			rows, _, err := run(t, f, "", submitArgs(t, tt.rating)...)
			if err != nil {
				t.Fatal(err)
			}
			var body struct {
				Scorecard struct {
					Rating int `json:"candidate_rating_id"`
				} `json:"scorecard"`
			}
			if err := json.Unmarshal([]byte(postsIn(f.seen())[0].Body), &body); err != nil {
				t.Fatal(err)
			}
			if body.Scorecard.Rating != tt.wantID || rows[0]["rating"] != tt.wantRow {
				t.Fatalf("sent id %d, row rating %v", body.Scorecard.Rating, rows[0]["rating"])
			}
		})
	}
}

func TestScorecardSubmitNotesFromStdin(t *testing.T) {
	f := submitSetup(t, landedScenario(3))
	rows, _, err := run(t, f, submitNotes+"\r\n\n", "scorecard", "submit", "2001", "--interview", "4001", "--rating", "yes", "--notes-file", "-")
	if err != nil {
		t.Fatal(err)
	}
	if got := postsIn(f.seen())[0].Body; got != submitBody(3, "2026-11-28") {
		t.Fatalf("body %s", got)
	}
	if rows[0]["scorecard_id"] != float64(8001) {
		t.Fatalf("row %v", rows[0])
	}
}

// A null interviewedAt is sent as today's local date, as the bundle does.
func TestScorecardSubmitNullInterviewedAtIsToday(t *testing.T) {
	sc := landedScenario(3)
	sc.page = submitPage(strings.Replace(submitScorecard(""), `"interviewedAt":"2026-11-28T23:30:00.000-08:00"`, `"interviewedAt":null`, 1), submitRatings, "null")
	f := submitSetup(t, sc)
	if _, _, err := run(t, f, "", submitArgs(t, "yes")...); err != nil {
		t.Fatal(err)
	}
	if got := postsIn(f.seen())[0].Body; got != submitBody(3, testNow.Format("2006-01-02")) {
		t.Fatalf("body %s", got)
	}
}

// The session user comes from the page, so a GREENHOUSE_COOKIE session,
// which stores no user id, can submit.
func TestScorecardSubmitEnvCookieSession(t *testing.T) {
	isolate(t)
	f := newFakeGreenhouse(t)
	serveSubmit(f, landedScenario(3))
	t.Setenv("GREENHOUSE_COOKIE", "_session_id=live-session")
	rows, _, err := run(t, f, "", submitArgs(t, "yes")...)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["scorecard_id"] != float64(8001) || len(postsIn(f.seen())) != 1 {
		t.Fatalf("rows %v", rows)
	}
}

func TestScorecardSubmitRefusals(t *testing.T) {
	blank := submitPage(submitScorecard(""), submitRatings, "null")
	first := func(body string) []http.HandlerFunc { return []http.HandlerFunc{jsonResp(200, body)} }
	open := first(submitInterviews("null"))
	tests := []struct {
		name       string
		args       []string // nil: the canonical invocation
		page       string
		interviews []http.HandlerFunc
		code       string
		hint       string
	}{
		{"unknown interview", []string{"--interview", "4999"}, blank, open, "interview_not_found", "greenhouse application interviews 2001"},
		{"interview without a kit", []string{"--interview", "4002"}, blank, open, "scorecard_form_unavailable", "/people/1001?application_id=2001"},
		{"not an interviewer", nil, blank, first(submitInterviews("")), "not_interviewer", "greenhouse application interviews 2001"},
		{"scorecard already submitted", nil, blank, first(submitInterviews(`{"id":8001}`)), "scorecard_exists", "greenhouse application scorecards 2001"},
		// The page of an existing scorecard would also read as a draft. The
		// interviewer's scorecard is the more useful answer.
		{"existing scorecard outranks draft evidence", nil, submitPage(submitScorecard(""), submitRatings, `"2026-11-30T10:00:00Z"`), first(submitInterviews(`{"id":8001}`)), "scorecard_exists", "application scorecards"},
		{"scorecard appeared before the write", nil, blank, []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews(`{"id":8001}`))}, "scorecard_exists", "application scorecards"},
		{"removed from the interview before the write", nil, blank, []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews(""))}, "not_interviewer", "application interviews"},
		{"interview gone before the write", nil, blank, []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, "[]")}, "interview_not_found", "application interviews"},
		{"question to answer", nil, submitPage(strings.Replace(submitScorecard(""), `"scorecardQuestionAnswers":[]`, `"scorecardQuestionAnswers":[{"id":null,"scorecardQuestion":{"id":1,"answerType":"text"}}]`, 1), submitRatings, "null"), open, "scorecard_needs_fields", "/guides/3001/people/1001?application_id=2001#scorecard"},
		{"attribute requires a note", nil, submitPage(strings.Replace(submitScorecard(""), `"require_note":false`, `"require_note":true`, 1), submitRatings, "null"), open, "scorecard_needs_fields", "#scorecard"},
		{"autosaved draft", nil, submitPage(submitScorecard(""), submitRatings, `"2026-11-30T10:00:00Z"`), open, "scorecard_draft_exists", "#scorecard"},
		{"notes already on the form", nil, submitPage(strings.Replace(submitScorecard(""), `"notes":null`, `"notes":"Carol Chen draft"`, 1), submitRatings, "null"), open, "scorecard_draft_exists", "#scorecard"},
		{"rating already on the form", nil, submitPage(strings.Replace(submitScorecard(""), `"candidateRatingId":null`, `"candidateRatingId":2`, 1), submitRatings, "null"), open, "scorecard_draft_exists", "#scorecard"},
		{"edit path", nil, submitPage(strings.Replace(submitScorecard(""), submitServedPath, "/scorecards/8001", 1), submitRatings, "null"), open, "parse_error", "--trace"},
		{"submit path of another application", nil, submitPage(strings.Replace(submitScorecard(""), submitServedPath, "/guides/3001/people/1001/scorecards?application_id=2002", 1), submitRatings, "null"), open, "parse_error", "--trace"},
		{"rating missing from the page", nil, submitPage(submitScorecard(""), `{"strong_no":1,"no":2,"neutral":5,"strong_yes":4}`, "null"), open, "parse_error", "--trace"},
		{"rating null on the page", nil, submitPage(submitScorecard(""), `{"strong_no":1,"no":2,"neutral":5,"yes":null,"strong_yes":4}`, "null"), open, "parse_error", "--trace"},
		{"page without the component", nil, `<html><body><div data-react-class="Other" data-react-props="{}"></div></body></html>`, open, "parse_error", "--trace"},
		{"page without currentUser", nil, `<html><body><div data-react-class="` + greenhouse.InterviewKitPageClass + `" data-react-props="` + html.EscapeString(`{"scorecard":`+submitScorecard("")+`,"ratings":`+submitRatings+`}`) + `"></div></body></html>`, open, "parse_error", "--trace"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := submitSetup(t, submitScenario{page: tt.page, interviews: tt.interviews, posts: []http.HandlerFunc{jsonResp(200, `{"status":"success"}`)}})
			args := submitArgs(t, "yes")
			if tt.args != nil {
				args[3], args[4] = tt.args[0], tt.args[1]
			}
			rows, _, err := run(t, f, "", args...)
			oErr := wantFatal(t, rows, err, tt.code)
			if !strings.Contains(oErr.Hint, tt.hint) {
				t.Errorf("hint %q should mention %q", oErr.Hint, tt.hint)
			}
			if oErr.Input != "2001" {
				t.Errorf("input %q", oErr.Input)
			}
			for _, leak := range []string{"Carol", "example.com", "555", submitNotes[:12]} {
				if strings.Contains(oErr.Detail+oErr.Hint, leak) {
					t.Errorf("error quotes %q: %+v", leak, oErr)
				}
			}
			reqs := f.seen()
			if len(postsIn(reqs)) != 0 || f.count("/dashboard") != 0 {
				t.Fatalf("a refusal sends no POST and fetches no CSRF token: %v", methodsOf(reqs))
			}
		})
	}
}

func TestScorecardSubmitPreflightFailures(t *testing.T) {
	tests := []struct {
		name   string
		break_ func(f *fakeGreenhouse)
		exit   int
		code   string
	}{
		{"unknown application", func(f *fakeGreenhouse) { f.handle(submitResolvePath, statusResp(500)) }, output.ExitGeneral, "application_not_found"},
		{"stages forbidden", func(f *fakeGreenhouse) { f.handle(submitStagesPath, statusResp(403)) }, output.ExitGeneral, "forbidden"},
		{"guide page forbidden", func(f *fakeGreenhouse) { f.handle(submitGuidePath, statusResp(403)) }, output.ExitGeneral, "forbidden"},
		{"guide page missing", func(f *fakeGreenhouse) { f.handle(submitGuidePath, statusResp(404)) }, output.ExitGeneral, "not_found"},
		{"session expired", func(f *fakeGreenhouse) { f.handle(submitGuidePath, signInResp()) }, output.ExitAuth, "not_authed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := submitSetup(t, landedScenario(3))
			tt.break_(f)
			rows, _, err := run(t, f, "", submitArgs(t, "yes")...)
			wantExit(t, err, tt.exit, tt.code)
			if len(rows) != 1 || meta(t, rows)["error"] != tt.code {
				t.Fatalf("rows %v", rows)
			}
			if len(postsIn(f.seen())) != 0 {
				t.Fatalf("no POST: %v", methodsOf(f.seen()))
			}
		})
	}
}

// A CSRF failure happens before any POST: its own code, no outcome read.
func TestScorecardSubmitCSRFFailureKeepsItsCode(t *testing.T) {
	f := submitSetup(t, landedScenario(3))
	f.handle("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head></head><body></body></html>")
	})
	rows, _, err := run(t, f, "", submitArgs(t, "yes")...)
	wantFatal(t, rows, err, "parse_error")
	if len(postsIn(f.seen())) != 0 || f.count(submitStagePath) != 2 || f.count(submitScorecardsPath) != 0 {
		t.Fatalf("requests %v", methodsOf(f.seen()))
	}
}

// The POST is never replayed: a retryable answer still means one POST, and
// the outcome is read with GETs.
func TestScorecardSubmitPostFailures(t *testing.T) {
	notLanded := []http.HandlerFunc{jsonResp(200, submitInterviews("null"))}
	landed := []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews(submitLanded))}
	tests := []struct {
		name       string
		post       http.HandlerFunc
		interviews []http.HandlerFunc
		scorecards http.HandlerFunc
		exit       int
		code       string // "" for a success row
		hint       string
	}{
		// An answer that does not prove the form rejected the request, with no
		// scorecard right afterward, is unknown: a create may still be landing.
		{"503 and nothing landed", statusResp(503), notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"429 and nothing landed", statusResp(429), notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"cloudflare challenge and nothing landed", challengeResp, notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"retry later body and nothing landed", retryLaterResp, notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"dropped connection and nothing landed", dropConnection, notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"dropped connection but it landed", dropConnection, landed, jsonResp(200, submitStored(3, submitNotes)), 0, "", ""},
		{"cloudflare challenge but it landed", challengeResp, landed, jsonResp(200, submitStored(3, submitNotes)), 0, "", ""},
		// A definitive rejection with no scorecard afterward: the POST's own error.
		{"422 and nothing landed", jsonResp(422, `{"error":"`+submitNotes[:20]+` is invalid"}`), notLanded, nil, output.ExitGeneral, "http_error", ""},
		{"404 and nothing landed", statusResp(404), notLanded, nil, output.ExitGeneral, "http_error", ""},
		{"403 and nothing landed", statusResp(403), notLanded, nil, output.ExitGeneral, "forbidden", ""},
		{"status error and nothing landed", jsonResp(200, `{"status":"error","message":"`+submitNotes[:20]+`"}`), notLanded, nil, output.ExitGeneral, "scorecard_rejected", "#scorecard"},
		// Failed POST, scorecard present with the requested rating: success.
		{"503 but it landed", statusResp(503), landed, jsonResp(200, submitStored(3, submitNotes)), 0, "", ""},
		{"status error but it landed", jsonResp(200, `{"status":"error"}`), landed, jsonResp(200, submitStored(3, submitNotes)), 0, "", ""},
		{"non-JSON 200 and it landed", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>ok</html>") }, landed, jsonResp(200, submitStored(3, submitNotes)), 0, "", ""},
		// Everything else is unknown.
		{"503 and a different rating landed", statusResp(503), landed, jsonResp(200, submitStored(2, submitNotes)), output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"accepted and a different rating landed", jsonResp(200, `{"status":"success"}`), landed, jsonResp(200, submitStored(2, submitNotes)), output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"accepted and nothing landed", jsonResp(200, `{"status":"success"}`), notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "greenhouse application scorecards 2001"},
		{"non-JSON 200 and nothing landed", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>ok</html>") }, notLanded, nil, output.ExitGeneral, "write_outcome_unknown", "application scorecards"},
		{"accepted and the interviews read fails", jsonResp(200, `{"status":"success"}`), []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews("null")), statusResp(500)}, nil, output.ExitGeneral, "write_outcome_unknown", "application scorecards"},
		{"503 and the interviews read fails", statusResp(503), []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews("null")), statusResp(503)}, nil, output.ExitGeneral, "write_outcome_unknown", "application scorecards"},
		{"accepted and the scorecards read fails", jsonResp(200, `{"status":"success"}`), landed, statusResp(500), output.ExitGeneral, "write_outcome_unknown", "application scorecards"},
		{"accepted and the scorecard is not listed", jsonResp(200, `{"status":"success"}`), landed, jsonResp(200, `{"scorecards":[]}`), output.ExitGeneral, "write_outcome_unknown", "application scorecards"},
		{"accepted and the interview vanished", jsonResp(200, `{"status":"success"}`), []http.HandlerFunc{jsonResp(200, submitInterviews("null")), jsonResp(200, submitInterviews("null")), jsonResp(200, "[]")}, nil, output.ExitGeneral, "write_outcome_unknown", "application scorecards"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := submitSetup(t, submitScenario{
				page:       submitPage(submitScorecard(""), submitRatings, "null"),
				interviews: tt.interviews, posts: []http.HandlerFunc{tt.post}, scorecards: tt.scorecards,
			})
			rows, _, err := run(t, f, "", submitArgs(t, "yes")...)
			reqs := f.seen()
			if n := len(postsIn(reqs)); n != 1 {
				t.Fatalf("want exactly one POST, got %d: %v", n, methodsOf(reqs))
			}
			if last := reqs[len(reqs)-1]; last.Method != http.MethodGet {
				t.Fatalf("the outcome is read after the POST: %v", methodsOf(reqs))
			}
			if tt.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) != 2 || rows[0]["scorecard_id"] != float64(8001) || rows[0]["rating"] != "yes" || rows[0]["notes"] != submitNotes {
					t.Fatalf("rows %v", rows)
				}
				return
			}
			oErr := wantExit(t, err, tt.exit, tt.code)
			if len(rows) != 1 || meta(t, rows)["error"] != tt.code {
				t.Fatalf("want only a trailer carrying %s: %v", tt.code, rows)
			}
			if !strings.Contains(oErr.Hint, tt.hint) {
				t.Errorf("hint %q should mention %q", oErr.Hint, tt.hint)
			}
			// A definitive rejection is not dressed up as an open outcome.
			if tt.code != "write_outcome_unknown" && strings.Contains(oErr.Hint, "application scorecards") {
				t.Errorf("a definitive %s carries the check hint: %q", tt.code, oErr.Hint)
			}
			// No hint on a sent create may tell the caller to simply rerun.
			if strings.Contains(strings.ToLower(oErr.Hint), "and rerun") {
				t.Errorf("hint tells the caller to rerun a create: %q", oErr.Hint)
			}
			// Neither the notes nor the server's echo of them reach the error.
			if strings.Contains(oErr.Detail+oErr.Hint, submitNotes[:12]) {
				t.Errorf("error quotes the notes: %+v", oErr)
			}
		})
	}
}

func challengeResp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprint(w, "<html><head><title>Just a moment...</title></head></html>")
}

func retryLaterResp(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, "Retry later\n")
}

// The interview's own stage is the one re-read, wherever it sits in the
// stage list.
func TestScorecardSubmitTargetInALaterStage(t *testing.T) {
	f := submitSetup(t, landedScenario(3))
	f.handle(submitStagesPath, jsonResp(200, `{"applicationStages":[
{"id":5002,"hpis_id":7002,"name":"Phone Screen","order":1,"tasks":[],"stage_interviews_path":"`+submitOtherStagePath+`"},
{"id":5001,"hpis_id":7001,"name":"Onsite","is_current_stage":true,"order":2,"tasks":[],"stage_interviews_path":"`+submitStagePath+`"}]}`))
	rows, _, err := run(t, f, "", submitArgs(t, "yes")...)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0]["scorecard_id"] != float64(8001) {
		t.Fatalf("rows %v", rows)
	}
	// First read, re-read before the POST, outcome read: all on stage 5001.
	if f.count(submitStagePath) != 3 || f.count(submitOtherStagePath) != 1 {
		t.Fatalf("requests %v", methodsOf(f.seen()))
	}
}

// not_authed on the POST never reached the form: its own code, exit 2, and
// no outcome read.
func TestScorecardSubmitPostNotAuthed(t *testing.T) {
	for name, post := range map[string]http.HandlerFunc{"401": statusResp(401), "sign-in redirect": signInResp()} {
		t.Run(name, func(t *testing.T) {
			sc := landedScenario(3)
			sc.posts = []http.HandlerFunc{post}
			f := submitSetup(t, sc)
			rows, _, err := run(t, f, "", submitArgs(t, "yes")...)
			wantExit(t, err, output.ExitAuth, "not_authed")
			if meta(t, rows)["error"] != "not_authed" {
				t.Fatalf("rows %v", rows)
			}
			reqs := f.seen()
			if len(postsIn(reqs)) != 1 || reqs[len(reqs)-1].Method != http.MethodPost {
				t.Fatalf("one POST and nothing after it: %v", methodsOf(reqs))
			}
		})
	}
}

// The guide page carries the candidate's contact data and attachment URLs
// under sidebar. None of it, and nothing of the notes or the request body,
// may reach the row, the trace, or an error.
func TestScorecardSubmitLeaksNothingFromThePage(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "internal", "greenhouse", "testdata", "interview_kit_ok.html"))
	if err != nil {
		t.Fatal(err)
	}
	sidebar := []string{"555 0100", "alice.adams@example.com", "Example Street", "person_attachments", "alice-adams-resume", "X-Amz-Signature", "Example Corp", "Systems design", "page-csrf-token", "Alice Adams", "alice@example.com"}
	for _, leak := range sidebar {
		if !strings.Contains(html.UnescapeString(string(page)), leak) {
			t.Fatalf("the fixture should carry %q", leak)
		}
	}
	const stored = "What the server kept."
	tests := []struct {
		name string
		post http.HandlerFunc
		code string
	}{
		{"success", jsonResp(200, `{"status":"success"}`), ""},
		{"rejected", jsonResp(422, `{"error":"`+submitNotes[:20]+`"}`), "http_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sc := landedScenario(3)
			sc.page = string(page)
			sc.posts = []http.HandlerFunc{tt.post}
			sc.scorecards = jsonResp(200, submitStored(3, stored))
			if tt.code != "" {
				sc.interviews = []http.HandlerFunc{jsonResp(200, submitInterviews("null"))}
			}
			f := submitSetup(t, sc)
			rows, stderr, err := run(t, f, "", append([]string{"--trace"}, submitArgs(t, "yes")...)...)
			out, _ := json.Marshal(rows)
			text := string(out) + stderr
			if tt.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				// The row's notes are the server's, not the request's.
				if rows[0]["notes"] != stored {
					t.Fatalf("row %v", rows[0])
				}
			} else {
				oErr := wantExit(t, err, output.ExitGeneral, tt.code)
				text += oErr.Detail + oErr.Hint + oErr.Endpoint
			}
			if !strings.Contains(stderr, `"path":"/guides/3001/people/1001/scorecards?application_id=2001"`) {
				t.Fatalf("the trace should name the POST: %s", stderr)
			}
			for _, leak := range append(sidebar, submitNotes[:12], "follow-through", "interviewer_id", "candidate_rating_id", testCSRFToken, "live-session") {
				if strings.Contains(text, leak) {
					t.Errorf("output leaks %q:\n%s", leak, text)
				}
			}
		})
	}
}

func TestScorecardSubmitFieldsProjection(t *testing.T) {
	f := submitSetup(t, landedScenario(3))
	rows, _, err := run(t, f, "", append([]string{"--fields", "scorecard_id,rating"}, submitArgs(t, "yes")...)...)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(rows[0]) != fmt.Sprint(map[string]any{"input": "2001", "scorecard_id": float64(8001), "rating": "yes"}) {
		t.Fatalf("row %v", rows[0])
	}
}
