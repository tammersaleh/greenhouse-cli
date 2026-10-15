package greenhouse

import (
	"slices"
)

// AlertsResponse is GET /people/<person>/applications/<app>/redesign/alerts
// (2026-10-15): {alerts:{dwellTime:[...], duplicate:{...}|null}}. Only the
// duplicate flags are decoded; dwellTime entries carry a name and a profile
// path and additional_message is prose naming the person.
type AlertsResponse struct {
	Alerts *struct {
		Duplicate *DuplicateAlert `json:"duplicate"`
	} `json:"alerts"`
}

// DuplicateAlert is alerts.duplicate: Greenhouse's own "possible duplicate"
// signal for the person of the application.
type DuplicateAlert struct {
	SameEmail    bool `json:"same_email"`
	SameName     bool `json:"same_name"`
	SamePhone    bool `json:"same_phone"`
	SameLinkedIn bool `json:"same_linkedin"`
}

// DuplicateAlert returns the duplicate alert, nil when Greenhouse flags
// nothing. A body without alerts is a ParseError, never "no duplicate".
func (r *AlertsResponse) DuplicateAlert() (*DuplicateAlert, error) {
	if r.Alerts == nil {
		return nil, &ParseError{What: "alerts response lacks alerts"}
	}
	return r.Alerts.Duplicate, nil
}

// Matches lists the true flags in a fixed order. An alert with no flag set
// still means Greenhouse flagged the person, so it reads as "duplicate".
func (d *DuplicateAlert) Matches() []string {
	var out []string
	for _, f := range []struct {
		on   bool
		name string
	}{{d.SameEmail, "same_email"}, {d.SameName, "same_name"}, {d.SamePhone, "same_phone"}, {d.SameLinkedIn, "same_linkedin"}} {
		if f.on {
			out = append(out, f.name)
		}
	}
	if len(out) == 0 {
		return []string{"duplicate"}
	}
	return out
}

// MergeModalResponse is GET .../redesign/merge_modal (2026-10-15):
// {potentialPrimaryPerson:{label, value}, secondaryPerson:{label, value},
// duplicatePersonOptionsPath, cardDetailsPath}. value is a person id; label
// is the person's name and is never decoded.
type MergeModalResponse struct {
	PotentialPrimaryPerson *IDOption `json:"potentialPrimaryPerson"`
	SecondaryPerson        *IDOption `json:"secondaryPerson"`
}

// IDOption is a {label, value} select option whose value is an id.
type IDOption struct {
	Value *int64 `json:"value"`
}

// Persons returns the person ids the modal pairs, ascending. One of them
// must be self (the person whose application was asked about) and another
// must differ from it; otherwise the modal does not describe a pair
// involving self and it is a ParseError.
func (m *MergeModalResponse) Persons(self int64) ([]int64, error) {
	var ids []int64
	for _, o := range []*IDOption{m.PotentialPrimaryPerson, m.SecondaryPerson} {
		if o == nil || o.Value == nil || *o.Value <= 0 || slices.Contains(ids, *o.Value) {
			continue
		}
		ids = append(ids, *o.Value)
	}
	if !slices.Contains(ids, self) {
		return nil, &ParseError{What: "merge_modal does not name the person asked about"}
	}
	if len(ids) < 2 {
		return nil, &ParseError{What: "merge_modal names no counterpart person"}
	}
	slices.Sort(ids)
	return ids, nil
}

// DuplicateApplication is one entry of DuplicateRow.Applications: a swept
// candidate row reduced to its identity and position.
type DuplicateApplication struct {
	PersonID      int64  `json:"person_id"`
	ApplicationID int64  `json:"application_id"`
	JobID         int64  `json:"job_id"`
	JobName       string `json:"job_name"`
	Stage         string `json:"stage"`
	StatusText    string `json:"status_text"`
	URL           string `json:"url"`
}

// DuplicateRow is one candidate duplicates row: a group of person ids, the
// signals that group them, and every swept application of the group.
type DuplicateRow struct {
	PersonIDs    []int64                `json:"person_ids"`
	Matches      []string               `json:"matches"`
	Applications []DuplicateApplication `json:"applications"`
	// URL is the profile of the first person, built by PageURL.
	URL string `json:"url"`
}

// Sweep accumulates candidate rows across jobs and statuses, keyed by
// application id so a row seen twice counts once, and remembers the order
// in which persons and applications first appeared.
type Sweep struct {
	persons  []int64
	byPerson map[int64][]DuplicateApplication
	seenApp  map[int64]bool
	all      []DuplicateApplication
}

// Add records one candidate row under jobName.
func (s *Sweep) Add(row CandidateRow, jobName string) {
	if s.byPerson == nil {
		s.byPerson = map[int64][]DuplicateApplication{}
		s.seenApp = map[int64]bool{}
	}
	if s.seenApp[row.ApplicationID] {
		return
	}
	s.seenApp[row.ApplicationID] = true
	app := DuplicateApplication{
		PersonID: row.PersonID, ApplicationID: row.ApplicationID, JobID: row.JobID,
		JobName: jobName, Stage: row.Stage, StatusText: row.StatusText, URL: row.URL,
	}
	if _, ok := s.byPerson[row.PersonID]; !ok {
		s.persons = append(s.persons, row.PersonID)
	}
	s.byPerson[row.PersonID] = append(s.byPerson[row.PersonID], app)
	s.all = append(s.all, app)
}

// Persons lists the distinct person ids in order of first appearance.
func (s *Sweep) Persons() []int64 {
	return append([]int64(nil), s.persons...)
}

// FirstApplication is the first swept application of a person, 0 when the
// person was not swept.
func (s *Sweep) FirstApplication(personID int64) int64 {
	apps := s.byPerson[personID]
	if len(apps) == 0 {
		return 0
	}
	return apps[0].ApplicationID
}

// SamePerson returns one row per person holding more than one application,
// in order of first appearance.
func (s *Sweep) SamePerson(pages PageURL) []DuplicateRow {
	var rows []DuplicateRow
	for _, pid := range s.persons {
		apps := s.byPerson[pid]
		if len(apps) < 2 {
			continue
		}
		rows = append(rows, DuplicateRow{
			PersonIDs:    []int64{pid},
			Matches:      []string{"same_person"},
			Applications: append([]DuplicateApplication(nil), apps...),
			URL:          pages.Person(pid),
		})
	}
	return rows
}

// CrossPerson builds the row for a group of person ids Greenhouse paired,
// with every swept application of any of them in sweep order. A group with
// no swept application still carries an empty array.
func (s *Sweep) CrossPerson(personIDs []int64, matches []string, pages PageURL) DuplicateRow {
	apps := []DuplicateApplication{}
	for _, app := range s.all {
		if slices.Contains(personIDs, app.PersonID) {
			apps = append(apps, app)
		}
	}
	return DuplicateRow{
		PersonIDs:    append([]int64(nil), personIDs...),
		Matches:      append([]string(nil), matches...),
		Applications: apps,
		URL:          pages.Person(personIDs[0]),
	}
}
