package greenhouse

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestDuplicateAlertMatches(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want []string
	}{
		{"phone only", `{"alerts":{"dwellTime":[],"duplicate":{"same_email":false,"same_name":false,"same_phone":true,"same_linkedin":false,"additional_message":"x"}}}`, []string{"same_phone"}},
		{"fixed order", `{"alerts":{"duplicate":{"same_linkedin":true,"same_email":true,"same_name":true,"same_phone":true}}}`, []string{"same_email", "same_name", "same_phone", "same_linkedin"}},
		{"present without flags", `{"alerts":{"duplicate":{"additional_message":""}}}`, []string{"duplicate"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp AlertsResponse
			if err := json.Unmarshal([]byte(tc.body), &resp); err != nil {
				t.Fatal(err)
			}
			d, err := resp.DuplicateAlert()
			if err != nil || d == nil {
				t.Fatalf("got %v, %v", d, err)
			}
			if got := d.Matches(); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("matches %v want %v", got, tc.want)
			}
		})
	}
}

func TestDuplicateAlertAbsent(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		wantParse bool
	}{
		{"null duplicate", `{"alerts":{"dwellTime":[],"duplicate":null}}`, false},
		{"no duplicate key", `{"alerts":{"dwellTime":[]}}`, false},
		{"no alerts key", `{"dwellTime":[]}`, true},
		{"null alerts", `{"alerts":null}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp AlertsResponse
			if err := json.Unmarshal([]byte(tc.body), &resp); err != nil {
				t.Fatal(err)
			}
			d, err := resp.DuplicateAlert()
			var pe *ParseError
			if tc.wantParse {
				if !errors.As(err, &pe) {
					t.Fatalf("got %v, %v want ParseError", d, err)
				}
				return
			}
			if err != nil || d != nil {
				t.Fatalf("got %v, %v want nil, nil", d, err)
			}
		})
	}
}

func TestMergeModalPersons(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		self      int64
		want      []int64
		wantParse bool
	}{
		{"self is secondary", `{"potentialPrimaryPerson":{"label":"Alice Adams","value":1003},"secondaryPerson":{"label":"Alice Adams","value":1002},"duplicatePersonOptionsPath":"/p","cardDetailsPath":"/c"}`, 1002, []int64{1002, 1003}, false},
		{"self is primary", `{"potentialPrimaryPerson":{"value":1002},"secondaryPerson":{"value":1003}}`, 1002, []int64{1002, 1003}, false},
		{"neither is self", `{"potentialPrimaryPerson":{"value":1005},"secondaryPerson":{"value":1004}}`, 1002, nil, true},
		{"only self", `{"potentialPrimaryPerson":{"value":1002},"secondaryPerson":null}`, 1002, nil, true},
		{"self twice", `{"potentialPrimaryPerson":{"value":1002},"secondaryPerson":{"value":1002}}`, 1002, nil, true},
		{"no values", `{"potentialPrimaryPerson":null,"secondaryPerson":{"label":"x"}}`, 1002, nil, true},
		{"non-positive counterpart ignored", `{"potentialPrimaryPerson":{"value":1002},"secondaryPerson":{"value":0}}`, 1002, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resp MergeModalResponse
			if err := json.Unmarshal([]byte(tc.body), &resp); err != nil {
				t.Fatal(err)
			}
			got, err := resp.Persons(tc.self)
			var pe *ParseError
			if tc.wantParse {
				if !errors.As(err, &pe) {
					t.Fatalf("got %v, %v want ParseError", got, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, %v want %v", got, err, tc.want)
			}
		})
	}
}

func TestDuplicatePaths(t *testing.T) {
	if got := AlertsPath(1001, 2001); got != "/people/1001/applications/2001/redesign/alerts" {
		t.Fatal(got)
	}
	if got := MergeModalPath(1001, 2001); got != "/people/1001/applications/2001/redesign/merge_modal" {
		t.Fatal(got)
	}
	if got := NewPageURL("https://x.example/").Person(1001); got != "https://x.example/people/1001" {
		t.Fatal(got)
	}
}

func sweepRow(personID, appID, jobID int64, stage string) CandidateRow {
	return CandidateRow{JobID: jobID, PersonID: personID, ApplicationID: appID, Name: "Alice Adams", Stage: stage, StatusText: "Awaiting review", URL: "u"}
}

func TestSweepSamePerson(t *testing.T) {
	pages := NewPageURL("https://x.example")
	names := map[int64]string{10: "Job Ten", 20: "Job Twenty"}
	var s Sweep
	s.Add(sweepRow(1001, 2001, 10, "A"), names[10])
	s.Add(sweepRow(1002, 2002, 10, "B"), names[10])
	s.Add(sweepRow(1003, 2003, 20, "C"), names[20])
	s.Add(sweepRow(1001, 2004, 20, "D"), names[20])
	s.Add(sweepRow(1001, 2004, 20, "D"), names[20]) // same application seen again (--status all overlap)
	s.Add(sweepRow(1003, 2005, 30, "E"), "")        // job the list did not name

	if got := s.Persons(); !reflect.DeepEqual(got, []int64{1001, 1002, 1003}) {
		t.Fatalf("persons %v", got)
	}
	if got := s.FirstApplication(1003); got != 2003 {
		t.Fatalf("first application %d", got)
	}
	rows := s.SamePerson(pages)
	want := []DuplicateRow{
		{
			PersonIDs: []int64{1001}, Matches: []string{"same_person"},
			Applications: []DuplicateApplication{
				{PersonID: 1001, ApplicationID: 2001, JobID: 10, JobName: "Job Ten", Stage: "A", StatusText: "Awaiting review", URL: "u"},
				{PersonID: 1001, ApplicationID: 2004, JobID: 20, JobName: "Job Twenty", Stage: "D", StatusText: "Awaiting review", URL: "u"},
			},
			URL: "https://x.example/people/1001",
		},
		{
			PersonIDs: []int64{1003}, Matches: []string{"same_person"},
			Applications: []DuplicateApplication{
				{PersonID: 1003, ApplicationID: 2003, JobID: 20, JobName: "Job Twenty", Stage: "C", StatusText: "Awaiting review", URL: "u"},
				{PersonID: 1003, ApplicationID: 2005, JobID: 30, JobName: "", Stage: "E", StatusText: "Awaiting review", URL: "u"},
			},
			URL: "https://x.example/people/1003",
		},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows\n got %+v\nwant %+v", rows, want)
	}
}

func TestSweepCrossPerson(t *testing.T) {
	pages := NewPageURL("https://x.example")
	var s Sweep
	s.Add(sweepRow(1002, 2002, 10, "B"), "Job Ten")
	s.Add(sweepRow(1003, 2003, 20, "C"), "Job Twenty")
	s.Add(sweepRow(1002, 2004, 20, "D"), "Job Twenty")

	row := s.CrossPerson([]int64{1002, 1003, 1009}, []string{"same_name", "same_phone"}, pages)
	want := DuplicateRow{
		PersonIDs: []int64{1002, 1003, 1009}, Matches: []string{"same_name", "same_phone"},
		Applications: []DuplicateApplication{
			{PersonID: 1002, ApplicationID: 2002, JobID: 10, JobName: "Job Ten", Stage: "B", StatusText: "Awaiting review", URL: "u"},
			{PersonID: 1003, ApplicationID: 2003, JobID: 20, JobName: "Job Twenty", Stage: "C", StatusText: "Awaiting review", URL: "u"},
			{PersonID: 1002, ApplicationID: 2004, JobID: 20, JobName: "Job Twenty", Stage: "D", StatusText: "Awaiting review", URL: "u"},
		},
		URL: "https://x.example/people/1002",
	}
	if !reflect.DeepEqual(row, want) {
		t.Fatalf("row\n got %+v\nwant %+v", row, want)
	}
	if row.Applications == nil {
		t.Fatal("applications must marshal as an array")
	}
	// A pair with no swept applications still yields an empty array.
	empty := s.CrossPerson([]int64{1008, 1009}, []string{"same_email"}, pages)
	if empty.Applications == nil || len(empty.Applications) != 0 {
		t.Fatalf("applications %v", empty.Applications)
	}
}
