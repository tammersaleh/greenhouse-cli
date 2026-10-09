package greenhouse

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseCandidateTable(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_ok.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{
		{PersonID: 1001, ApplicationID: 2001, Name: "Alice Adams", Company: "Example Corp", Stage: "Application Review", StatusText: "Awaiting review"},
		{PersonID: 1002, ApplicationID: 2002, Name: "Bob Brown", Company: "Example Labs", Stage: "Preliminary Phone Screen", StatusText: "Interview scheduled", Job: "Example Engineer", InterviewKitPending: true},
		{PersonID: 1003, ApplicationID: 2003, Name: "Carol Chen", Stage: "Offer"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got.Rows, want)
	}
	if !reflect.DeepEqual(got.Pages, []int{2, 3}) {
		t.Fatalf("pages: %v", got.Pages)
	}
}

func TestParseCandidateTableEscaped(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_escaped.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{{
		PersonID: 1004, ApplicationID: 2004,
		Name:    `Dana & Dee "DD" &lt;b&gt; Díaz 🌱`,
		Company: "Example & Sons &lt;Ltd&gt;",
		Stage:   "Hiring & Manager Review", StatusText: `Needs "decision"`,
	}}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got.Rows, want)
	}
	if !reflect.DeepEqual(got.Pages, []int{1, 2}) {
		t.Fatalf("pages: %v", got.Pages)
	}
}

func TestParseCandidateTableEmpty(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_empty.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 0 || len(got.Pages) != 0 {
		t.Fatalf("want empty result, got %+v", got)
	}
}

func TestParseCandidateTableErrors(t *testing.T) {
	for _, tt := range []struct{ name, file string }{
		{"no candidate table", "candidates_missing.html"},
		{"row without numeric ids", "candidates_bad_row.html"},
		{"person cells without the candidate row class", "candidates_rowless.html"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseCandidateTable(fixture(t, tt.file))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("want ParseError, got %v", err)
			}
		})
	}
	var pe *ParseError
	if _, err := ParseCandidateTable(nil); !errors.As(err, &pe) {
		t.Fatalf("empty body: %v", err)
	}
}

func TestHasPageAfter(t *testing.T) {
	for _, tt := range []struct {
		pages []int
		n     int
		want  bool
	}{
		{[]int{2, 3}, 1, true},
		{[]int{1, 3}, 2, true},
		{[]int{1, 2}, 3, false},
		{[]int{1, 2}, 2, false},
		{nil, 1, false},
	} {
		if got := HasPageAfter(tt.pages, tt.n); got != tt.want {
			t.Errorf("HasPageAfter(%v, %d) = %v", tt.pages, tt.n, got)
		}
	}
}
