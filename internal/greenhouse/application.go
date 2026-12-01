package greenhouse

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Application detail endpoints, as served on 2026-10-09. Paths and hrefs
// the CLI never emits are not decoded; raw lists passed through to output
// go through StripPaths.

// ApplicationResolvePath answers 302 Location: /people/<person>?application_id=<app>.
func ApplicationResolvePath(appID int64) string {
	return fmt.Sprintf("/applications/%d", appID)
}

// RedesignPath is one of the /people/<person>/applications/<app>/redesign/*
// JSON endpoints.
func RedesignPath(personID, appID int64, suffix string) string {
	return fmt.Sprintf("/people/%d/applications/%d/redesign/%s", personID, appID, suffix)
}

// CandidateHeaderPath is the candidate profile header for one application.
func CandidateHeaderPath(personID, appID int64) string {
	return fmt.Sprintf("/candidate_profiles/%d/header?application_id=%d", personID, appID)
}

// ServerPath reduces a path or absolute URL the server wrote to the path
// and query the client should request.
func ServerPath(p string) (string, error) {
	u, err := url.Parse(p)
	if err != nil || u.Path == "" {
		return "", fmt.Errorf("%q is not a path", p)
	}
	if u.RawQuery == "" {
		return u.EscapedPath(), nil
	}
	return u.EscapedPath() + "?" + u.RawQuery, nil
}

// ParseApplicationRedirect reads the person id from the resolver's Location
// (absolute or relative): path /people/<person> with an optional
// application_id that, when present, must equal appID.
func ParseApplicationRedirect(location string, appID int64) (int64, error) {
	u, err := url.Parse(location)
	if err != nil {
		return 0, fmt.Errorf("redirect location %q is not a URL", location)
	}
	rest, ok := strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), "/people/")
	if !ok || strings.Contains(rest, "/") {
		return 0, fmt.Errorf("redirect path %q is not /people/<person>", u.Path)
	}
	person, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || person <= 0 {
		return 0, fmt.Errorf("redirect path %q has no numeric person id", u.Path)
	}
	if q := u.Query().Get("application_id"); q != "" && q != strconv.FormatInt(appID, 10) {
		return 0, fmt.Errorf("redirect names application %s, not %d", q, appID)
	}
	return person, nil
}

// LabeledValue is a {type, value} pair (email, phone, address).
type LabeledValue struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type labelOption struct {
	Label string `json:"label"`
}

// CandidateDetails is GET .../redesign/candidate_details.
type CandidateDetails struct {
	CandidateName *struct {
		FirstName     string  `json:"first_name"`
		LastName      string  `json:"last_name"`
		FullName      string  `json:"full_name"`
		PreferredName *string `json:"preferred_name"`
	} `json:"candidateName"`
	Details struct {
		CurrentJob struct {
			Title   *string `json:"title"`
			Company *string `json:"company"`
		} `json:"currentJob"`
		Educations  []any `json:"educations"`
		Employments []any `json:"employments"`
		Websites    []any `json:"websites"`
		Addresses   []struct {
			Value string      `json:"value"`
			Type  labelOption `json:"address_type_id"`
		} `json:"addresses"`
		CustomFields []struct {
			Name  string          `json:"name"`
			Value json.RawMessage `json:"value"`
		} `json:"customFields"`
	} `json:"details"`
	Pronouns *string `json:"pronouns"`
	Location *string `json:"location"`
}

// ApplicationDetails is GET .../redesign/application_details.
// jobPostQuestions is nil when the key is null or absent.
type ApplicationDetails struct {
	Details struct {
		ApplicationDate string `json:"applicationDate"`
		JobName         string `json:"jobName"`
		JobLocation     string `json:"jobLocation"`
	} `json:"details"`
	JobPostQuestions *jobPostQuestions `json:"jobPostQuestions"`
}

// jobPostQuestions is the job post's application questions with this
// candidate's answers. status is "submitted" or "to_be_sent" (then
// questions is empty); neither changes the row.
type jobPostQuestions struct {
	Questions []jobPostQuestion `json:"questions"`
}

// jobPostQuestion is one jobPostQuestions.questions[] entry. value is a
// string live (plain or an HTML fragment) but is kept raw so any other
// shape passes through like a custom field value. description is not read.
type jobPostQuestion struct {
	Label   string          `json:"label"`
	Value   json.RawMessage `json:"value"`
	Private bool            `json:"private"`
}

// QuestionAnswer is one application get questions[] entry. Answer is the
// value as served (null when unanswered); AnswerText is its BodyText when
// it is a string, null otherwise.
type QuestionAnswer struct {
	Question   string  `json:"question"`
	Answer     any     `json:"answer"`
	AnswerText *string `json:"answer_text"`
	Private    bool    `json:"private"`
}

// CandidateHeader is GET /candidate_profiles/<person>/header. resume is
// decoded only for presence.
type CandidateHeader struct {
	StatusLabels struct {
		IsPrivate bool `json:"isPrivate"`
		Source    struct {
			Referral bool   `json:"referral"`
			Internal bool   `json:"internal"`
			Agency   bool   `json:"agency"`
			Display  string `json:"display"`
		} `json:"source"`
	} `json:"statusLabels"`
	Tags       []labelOption `json:"tags"`
	IsFollowed bool          `json:"isFollowed"`
	JobID      int64         `json:"jobId"`
	Emails     []struct {
		Address string      `json:"email_address"`
		Type    labelOption `json:"email_type"`
	} `json:"emails"`
	PhoneNumbers []struct {
		Number string      `json:"phone_number"`
		Type   labelOption `json:"phone_type"`
	} `json:"phoneNumbers"`
	Resume *struct {
		ID int64 `json:"id"`
	} `json:"resume"`
}

// ApplicationStagesResponse is GET .../redesign/stages. ApplicationStages is
// a pointer so a payload without the key is a ParseError.
type ApplicationStagesResponse struct {
	ApplicationStages *[]ApplicationStage `json:"applicationStages"`
}

// ApplicationStage is one entry of applicationStages.
type ApplicationStage struct {
	ID                  int64       `json:"id"`
	HPISID              int64       `json:"hpis_id"`
	Name                string      `json:"name"`
	IsCurrentStage      bool        `json:"is_current_stage"`
	AppReviewable       bool        `json:"app_reviewable"`
	Order               int         `json:"order"`
	Tasks               []StageTask `json:"tasks"`
	EnteredDate         *string     `json:"entered_date"`
	ExitDate            *string     `json:"exit_date"`
	DaysInStage         *int        `json:"days_in_stage"`
	StageInterviewsPath string      `json:"stage_interviews_path"`
}

// StageTask is one entry of an application stage's tasks.
type StageTask struct {
	Type       string  `json:"type"`
	Status     string  `json:"status"`
	ActionTime *string `json:"action_time"`
	Payload    struct {
		Name string `json:"name"`
	} `json:"payload"`
}

// ScorecardsResponse is GET .../redesign/scorecards.
type ScorecardsResponse struct {
	Scorecards *[]Scorecard `json:"scorecards"`
}

// Scorecard is one submitted scorecard, as served in scorecards[] and in
// an interviewer's scorecard field.
type Scorecard struct {
	ID                    int64  `json:"id"`
	Notes                 string `json:"notes"`
	InterviewName         string `json:"interview_name"`
	InterviewerName       string `json:"interviewer_name"`
	OverallRecommendation string `json:"overall_recommendation"`
	UpdatedAt             string `json:"updated_at"`
	Edited                bool   `json:"edited"`
	CandidateAttributes   []any  `json:"candidate_attributes"`
	ScorecardQuestions    []any  `json:"scorecard_questions"`
	// CandidateRatingID is read only by scorecard submit, to verify what
	// landed. Rows report overall_recommendation.
	CandidateRatingID *int `json:"candidate_rating_id"`
}

// VideoProvider is the object video_conferencing_provider carries since
// 2026-10-16 ({"key":"zoom"}); it was a bare string during discovery.
type VideoProvider struct {
	Key string `json:"key"`
}

// StageInterview is one entry of GET /application_stages/<stage>/interviews/redesign.
type StageInterview struct {
	ID                        *int64         `json:"id"`
	StartsAt                  *string        `json:"starts_at"`
	EndsAt                    *string        `json:"ends_at"`
	HiringPlanInterviewStepID *int64         `json:"hiring_plan_interview_step_id"`
	Location                  *string        `json:"location"`
	VideoConferencingProvider *VideoProvider `json:"video_conferencing_provider"`
	Name                      string         `json:"name"`
	Priority                  int            `json:"priority"`
	TakeHomeTest              bool           `json:"take_home_test"`
	Status                    string         `json:"status"`
	ScorecardOnly             bool           `json:"scorecard_only"`
	InterviewKitID            *int64         `json:"interview_kit_id"`
	Interviewers              []struct {
		DisplayName    string `json:"display_name"`
		UserID         int64  `json:"user_id"`
		NeedsScorecard bool   `json:"needs_scorecard"`
		Scorecard      *struct {
			ID int64 `json:"id"`
		} `json:"scorecard"`
	} `json:"interviewers"`
}

// key returns the provider name, or nil for a null provider or one
// without a key.
func (v *VideoProvider) key() *string {
	if v == nil || v.Key == "" {
		return nil
	}
	k := v.Key
	return &k
}

// ActivityFeedResponse is GET .../redesign/activity_feed. HasMore is the
// server's flag; no cursor is known, so the CLI only reports it.
type ActivityFeedResponse struct {
	ActivityFeed *[]Activity `json:"activity_feed"`
	HasMore      bool        `json:"has_more"`
}

// Activity is one feed entry.
type Activity struct {
	ID         int64   `json:"id"`
	Type       string  `json:"type"`
	Author     string  `json:"author"`
	Subject    *string `json:"subject"`
	Body       string  `json:"body"`
	CreatedAt  string  `json:"created_at"`
	Visibility string  `json:"visibility"`
	EmailFrom  string  `json:"email_from"`
	EmailTo    string  `json:"email_to"`
	EmailCC    string  `json:"email_cc"`
}

// ApplicationRow is one application get row.
type ApplicationRow struct {
	Input          string           `json:"input"`
	ApplicationID  int64            `json:"application_id"`
	PersonID       int64            `json:"person_id"`
	JobID          int64            `json:"job_id"`
	JobName        string           `json:"job_name"`
	JobLocation    string           `json:"job_location"`
	AppliedAt      string           `json:"applied_at"`
	AppliedAtISO   string           `json:"applied_at_iso,omitempty"`
	Name           string           `json:"name"`
	FirstName      string           `json:"first_name"`
	LastName       string           `json:"last_name"`
	PreferredName  *string          `json:"preferred_name"`
	Pronouns       *string          `json:"pronouns"`
	Emails         []LabeledValue   `json:"emails"`
	Phones         []LabeledValue   `json:"phones"`
	Addresses      []LabeledValue   `json:"addresses"`
	Location       *string          `json:"location"`
	Company        *string          `json:"company"`
	Title          *string          `json:"title"`
	Employment     []any            `json:"employment"`
	Education      []any            `json:"education"`
	Websites       []any            `json:"websites"`
	Source         string           `json:"source"`
	IsReferral     bool             `json:"is_referral"`
	IsInternal     bool             `json:"is_internal"`
	IsAgency       bool             `json:"is_agency"`
	IsPrivate      bool             `json:"is_private"`
	Tags           []string         `json:"tags"`
	Followed       bool             `json:"followed"`
	CurrentStage   *string          `json:"current_stage"`
	CurrentStageID *int64           `json:"current_stage_id"`
	HasResume      bool             `json:"has_resume"`
	CustomFields   map[string]any   `json:"custom_fields"`
	Questions      []QuestionAnswer `json:"questions"`
	// URL is built by the CLI from --api-url (PageURL) and the ids. The
	// raw passthroughs above go through StripPaths; this typed field does
	// not, and a key named exactly "url" is exempt from it anyway.
	URL string `json:"url"`
}

// NewApplicationRow joins the four detail payloads into one row. A
// candidate_details without candidateName or a stages payload without
// applicationStages is a ParseError.
func NewApplicationRow(input string, appID, personID int64, cd *CandidateDetails, ad *ApplicationDetails, hd *CandidateHeader, st *ApplicationStagesResponse, pages PageURL) (*ApplicationRow, error) {
	if cd.CandidateName == nil {
		return nil, &ParseError{What: "candidate_details lacks candidateName"}
	}
	if st.ApplicationStages == nil {
		return nil, &ParseError{What: "stages lacks applicationStages"}
	}
	row := &ApplicationRow{
		Input: input, ApplicationID: appID, PersonID: personID, JobID: hd.JobID,
		JobName: ad.Details.JobName, JobLocation: ad.Details.JobLocation, AppliedAt: ad.Details.ApplicationDate,
		Name: cd.CandidateName.FullName, FirstName: cd.CandidateName.FirstName, LastName: cd.CandidateName.LastName,
		PreferredName: cd.CandidateName.PreferredName, Pronouns: cd.Pronouns,
		Emails: make([]LabeledValue, 0, len(hd.Emails)), Phones: make([]LabeledValue, 0, len(hd.PhoneNumbers)),
		Addresses: make([]LabeledValue, 0, len(cd.Details.Addresses)), Location: cd.Location,
		Company: cd.Details.CurrentJob.Company, Title: cd.Details.CurrentJob.Title,
		Employment: stripList(cd.Details.Employments), Education: stripList(cd.Details.Educations), Websites: stripList(cd.Details.Websites),
		Source: hd.StatusLabels.Source.Display, IsReferral: hd.StatusLabels.Source.Referral,
		IsInternal: hd.StatusLabels.Source.Internal, IsAgency: hd.StatusLabels.Source.Agency,
		IsPrivate: hd.StatusLabels.IsPrivate, Tags: make([]string, 0, len(hd.Tags)), Followed: hd.IsFollowed,
		HasResume: hd.Resume != nil, CustomFields: map[string]any{}, Questions: []QuestionAnswer{},
		URL: pages.Application(personID, appID),
	}
	if iso, ok := HumanDateISO(ad.Details.ApplicationDate); ok {
		row.AppliedAtISO = iso
	}
	for _, e := range hd.Emails {
		row.Emails = append(row.Emails, LabeledValue{Type: e.Type.Label, Value: e.Address})
	}
	for _, p := range hd.PhoneNumbers {
		row.Phones = append(row.Phones, LabeledValue{Type: p.Type.Label, Value: p.Number})
	}
	for _, a := range cd.Details.Addresses {
		row.Addresses = append(row.Addresses, LabeledValue{Type: a.Type.Label, Value: a.Value})
	}
	for _, t := range hd.Tags {
		row.Tags = append(row.Tags, t.Label)
	}
	for _, s := range *st.ApplicationStages {
		if s.IsCurrentStage {
			name, id := s.Name, s.ID
			row.CurrentStage, row.CurrentStageID = &name, &id
			break
		}
	}
	for _, f := range cd.Details.CustomFields {
		if len(f.Value) == 0 || string(f.Value) == "null" {
			continue
		}
		var v any
		if err := json.Unmarshal(f.Value, &v); err != nil {
			return nil, &ParseError{What: fmt.Sprintf("customFields %q value: %v", f.Name, err)}
		}
		row.CustomFields[f.Name] = StripPaths(v)
	}
	if ad.JobPostQuestions != nil {
		for _, q := range ad.JobPostQuestions.Questions {
			qa := QuestionAnswer{Question: q.Label, Private: q.Private}
			if len(q.Value) > 0 && string(q.Value) != "null" {
				var v any
				if err := json.Unmarshal(q.Value, &v); err != nil {
					return nil, &ParseError{What: fmt.Sprintf("jobPostQuestions %q value: %v", q.Label, err)}
				}
				qa.Answer = StripPaths(v)
				if s, ok := v.(string); ok {
					text := BodyText(s)
					qa.AnswerText = &text
				}
			}
			row.Questions = append(row.Questions, qa)
		}
	}
	return row, nil
}

// stripList passes a raw server list through StripPaths; nil becomes [].
func stripList(items []any) []any {
	if items == nil {
		return []any{}
	}
	return StripPaths(items).([]any)
}

// ScorecardRow is one application scorecards row.
type ScorecardRow struct {
	Input                 string `json:"input"`
	ApplicationID         int64  `json:"application_id"`
	ScorecardID           int64  `json:"scorecard_id"`
	Interview             string `json:"interview"`
	Interviewer           string `json:"interviewer"`
	InterviewerID         *int64 `json:"interviewer_id"`
	IsMine                *bool  `json:"is_mine"`
	SubmittedAt           string `json:"submitted_at"`
	OverallRecommendation string `json:"overall_recommendation"`
	Edited                bool   `json:"edited"`
	Body                  string `json:"body"`
	BodyText              string `json:"body_text"`
	Attributes            []any  `json:"attributes"`
	Questions             []any  `json:"questions"`
}

// NewScorecardRows maps scorecards[] to rows. A payload without the key is
// a ParseError; [] is zero rows. owners maps scorecard id to the user who
// submitted it (ScorecardOwners); a scorecard not in it has a null
// interviewer_id. sessionUserID is the signed-in user, 0 when unknown.
// is_mine is true or false only when both sides are known, else null.
func NewScorecardRows(input string, appID int64, resp *ScorecardsResponse, owners map[int64]int64, sessionUserID int64) ([]ScorecardRow, error) {
	if resp.Scorecards == nil {
		return nil, &ParseError{What: "scorecards lacks scorecards"}
	}
	rows := make([]ScorecardRow, 0, len(*resp.Scorecards))
	for _, s := range *resp.Scorecards {
		row := ScorecardRow{
			Input: input, ApplicationID: appID, ScorecardID: s.ID, Interview: s.InterviewName,
			Interviewer: s.InterviewerName, SubmittedAt: s.UpdatedAt, OverallRecommendation: s.OverallRecommendation,
			Edited: s.Edited, Body: s.Notes, BodyText: BodyText(s.Notes),
			Attributes: stripList(s.CandidateAttributes), Questions: stripList(s.ScorecardQuestions),
		}
		if uid, ok := owners[s.ID]; ok {
			row.InterviewerID = &uid
			if sessionUserID != 0 {
				mine := uid == sessionUserID
				row.IsMine = &mine
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// StageInterviews is one application stage with its interviews, the
// result of GET stages then GET stage_interviews_path per stage.
type StageInterviews struct {
	Stage      ApplicationStage
	Interviews []StageInterview
}

// ScorecardOwners maps scorecard id to the submitting interviewer's user_id
// across every stage, from interviewers[].scorecard.id. The scorecards
// endpoint names interviewers but carries no id, so this is the only join
// from a scorecard to a user. Nil for no stages.
func ScorecardOwners(stages []StageInterviews) map[int64]int64 {
	if len(stages) == 0 {
		return nil
	}
	owners := map[int64]int64{}
	for _, st := range stages {
		for _, iv := range st.Interviews {
			for _, p := range iv.Interviewers {
				// A zero user_id is a missing one, never a match.
				if p.Scorecard != nil && p.UserID != 0 {
					owners[p.Scorecard.ID] = p.UserID
				}
			}
		}
	}
	return owners
}

// TaskRow is one entry of ApplicationStageRow.Tasks.
type TaskRow struct {
	Type       string  `json:"type"`
	Status     string  `json:"status"`
	Name       string  `json:"name"`
	ActionTime *string `json:"action_time"`
}

// ApplicationStageRow is one application stages row.
type ApplicationStageRow struct {
	Input            string    `json:"input"`
	ApplicationID    int64     `json:"application_id"`
	StageID          int64     `json:"stage_id"`
	InterviewStageID int64     `json:"interview_stage_id"`
	Stage            string    `json:"stage"`
	Order            int       `json:"order"`
	IsCurrent        bool      `json:"is_current"`
	AppReviewable    bool      `json:"app_reviewable"`
	EnteredAt        *string   `json:"entered_at"`
	ExitedAt         *string   `json:"exited_at"`
	DaysInStage      *int      `json:"days_in_stage"`
	TaskCount        int       `json:"task_count"`
	Tasks            []TaskRow `json:"tasks"`
}

// NewApplicationStageRows maps applicationStages to rows, in server order.
func NewApplicationStageRows(input string, appID int64, resp *ApplicationStagesResponse) ([]ApplicationStageRow, error) {
	if resp.ApplicationStages == nil {
		return nil, &ParseError{What: "stages lacks applicationStages"}
	}
	rows := make([]ApplicationStageRow, 0, len(*resp.ApplicationStages))
	for _, s := range *resp.ApplicationStages {
		row := ApplicationStageRow{
			Input: input, ApplicationID: appID, StageID: s.ID, InterviewStageID: s.HPISID, Stage: s.Name,
			Order: s.Order, IsCurrent: s.IsCurrentStage, AppReviewable: s.AppReviewable,
			EnteredAt: s.EnteredDate, ExitedAt: s.ExitDate, DaysInStage: s.DaysInStage,
			TaskCount: len(s.Tasks), Tasks: make([]TaskRow, 0, len(s.Tasks)),
		}
		for _, t := range s.Tasks {
			row.Tasks = append(row.Tasks, TaskRow{Type: t.Type, Status: t.Status, Name: t.Payload.Name, ActionTime: t.ActionTime})
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// InterviewerRow is one entry of InterviewRow.Interviewers.
type InterviewerRow struct {
	Name               string `json:"name"`
	UserID             int64  `json:"user_id"`
	NeedsScorecard     bool   `json:"needs_scorecard"`
	ScorecardID        *int64 `json:"scorecard_id"`
	ScorecardSubmitted bool   `json:"scorecard_submitted"`
}

// InterviewRow is one application interviews row.
type InterviewRow struct {
	Input              string           `json:"input"`
	ApplicationID      int64            `json:"application_id"`
	Stage              string           `json:"stage"`
	StageID            int64            `json:"stage_id"`
	InterviewStageID   int64            `json:"interview_stage_id"`
	Interview          string           `json:"interview"`
	InterviewID        *int64           `json:"interview_id"`
	InterviewStepID    *int64           `json:"interview_step_id"`
	Status             string           `json:"status"`
	ScheduledAt        *string          `json:"scheduled_at"`
	EndsAt             *string          `json:"ends_at"`
	Location           *string          `json:"location"`
	VideoProvider      *string          `json:"video_provider"`
	Interviewers       []InterviewerRow `json:"interviewers"`
	ScorecardSubmitted bool             `json:"scorecard_submitted"`
	TakeHomeTest       bool             `json:"take_home_test"`
	ScorecardOnly      bool             `json:"scorecard_only"`
	Priority           int              `json:"priority"`
	InterviewKitID     *int64           `json:"interview_kit_id"`
	// ScorecardURL is the interview's scorecard form, built by the CLI
	// (PageURL.Scorecard) from --api-url and the ids, never copied from
	// new_scorecard_path. Null without a kit id.
	ScorecardURL *string `json:"scorecard_url"`
}

// NewInterviewRows maps one stage's interviews to rows, in server order.
func NewInterviewRows(input string, appID, personID int64, stage ApplicationStage, ivs []StageInterview, pages PageURL) []InterviewRow {
	rows := make([]InterviewRow, 0, len(ivs))
	for _, iv := range ivs {
		row := InterviewRow{
			Input: input, ApplicationID: appID, Stage: stage.Name, StageID: stage.ID, InterviewStageID: stage.HPISID,
			Interview: iv.Name, InterviewID: iv.ID, InterviewStepID: iv.HiringPlanInterviewStepID, Status: iv.Status,
			ScheduledAt: iv.StartsAt, EndsAt: iv.EndsAt, Location: iv.Location, VideoProvider: iv.VideoConferencingProvider.key(),
			Interviewers: make([]InterviewerRow, 0, len(iv.Interviewers)),
			TakeHomeTest: iv.TakeHomeTest, ScorecardOnly: iv.ScorecardOnly, Priority: iv.Priority,
			InterviewKitID: iv.InterviewKitID,
		}
		if iv.InterviewKitID != nil {
			u := pages.Scorecard(*iv.InterviewKitID, personID, appID)
			row.ScorecardURL = &u
		}
		for _, p := range iv.Interviewers {
			ir := InterviewerRow{Name: p.DisplayName, UserID: p.UserID, NeedsScorecard: p.NeedsScorecard}
			if p.Scorecard != nil {
				id := p.Scorecard.ID
				ir.ScorecardID, ir.ScorecardSubmitted = &id, true
				row.ScorecardSubmitted = true
			}
			row.Interviewers = append(row.Interviewers, ir)
		}
		rows = append(rows, row)
	}
	return rows
}

// ActivityRow is one application activity row. Email fields are omitted
// when empty.
type ActivityRow struct {
	Input         string  `json:"input"`
	ApplicationID int64   `json:"application_id"`
	ActivityID    int64   `json:"activity_id"`
	Kind          string  `json:"kind"`
	Author        string  `json:"author"`
	CreatedAt     string  `json:"created_at"`
	Subject       *string `json:"subject"`
	Visibility    string  `json:"visibility"`
	EmailFrom     string  `json:"email_from,omitempty"`
	EmailTo       string  `json:"email_to,omitempty"`
	EmailCC       string  `json:"email_cc,omitempty"`
	Body          string  `json:"body"`
	BodyText      string  `json:"body_text"`
}

// NewActivityRows maps activity_feed to rows, in server order.
func NewActivityRows(input string, appID int64, resp *ActivityFeedResponse) ([]ActivityRow, error) {
	if resp.ActivityFeed == nil {
		return nil, &ParseError{What: "activity_feed lacks activity_feed"}
	}
	rows := make([]ActivityRow, 0, len(*resp.ActivityFeed))
	for _, a := range *resp.ActivityFeed {
		rows = append(rows, ActivityRow{
			Input: input, ApplicationID: appID, ActivityID: a.ID, Kind: a.Type, Author: a.Author,
			CreatedAt: a.CreatedAt, Subject: a.Subject, Visibility: a.Visibility,
			EmailFrom: a.EmailFrom, EmailTo: a.EmailTo, EmailCC: a.EmailCC,
			Body: a.Body, BodyText: BodyText(a.Body),
		})
	}
	return rows, nil
}
