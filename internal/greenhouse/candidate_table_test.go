package greenhouse

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseCandidateTable(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_ok.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{
		{PersonID: 1001, ApplicationID: 2001, InterviewStageID: ptr(7001), Name: "Alice Adams", Company: "Example Corp", Stage: "Application Review", StatusText: "Awaiting review"},
		{PersonID: 1002, ApplicationID: 2002, InterviewStageID: ptr(7002), Name: "Bob Brown", Company: "Example Labs", Stage: "Preliminary Phone Screen", StatusText: "Interview scheduled", Job: "Example Engineer", InterviewKitPending: true},
		{PersonID: 1003, ApplicationID: 2003, Name: "Carol Chen", Stage: "Offer"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got.Rows, want)
	}
	if !reflect.DeepEqual(got.Pages, []int{2, 3}) {
		t.Fatalf("pages: %v", got.Pages)
	}
}

// Rejected and hired rows put the status first: "<span class="status-*">Rejected</span> <date> · <Stage>".
func TestParseCandidateTableStatusFirst(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_rejected.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{
		{PersonID: 1005, ApplicationID: 2005, InterviewStageID: ptr(7005), Name: "Eve Evans", Company: "Example Inc", Stage: "Hiring Manager Review", StatusText: "Rejected Sep 30, 2026"},
		{PersonID: 1006, ApplicationID: 2006, InterviewStageID: ptr(7006), Name: "Frank Foster", Stage: "Offer", StatusText: "Hired Oct 1, 2026"},
		{PersonID: 1007, ApplicationID: 2007, Name: "Grace Green", StatusText: "Rejected"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got.Rows, want)
	}
	if !reflect.DeepEqual(got.Pages, []int{1, 2}) {
		t.Fatalf("pages: %v", got.Pages)
	}
}

func TestParseCandidateTableEscaped(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_escaped.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{{
		PersonID: 1004, ApplicationID: 2004, InterviewStageID: ptr(7004),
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
	for _, tt := range []struct{ name, file, want string }{
		{"no header table", "candidates_missing.html", "no tr.table-header"},
		{"row without numeric ids", "candidates_bad_row.html", "non-numeric person id"},
		{"person table without the candidate row class", "candidates_rowless.html", "1 person tables but 0 candidate rows"},
		{"person cells without tables or rows", "candidates_cells_only.html", "2 person cells but 0 person tables"},
		{"application attribute disagrees with the link", "candidates_mismatch.html", `application="2999" disagrees`},
		{"person attribute disagrees with the link", "candidates_mismatch_person.html", `person="1999" disagrees`},
		{"non-numeric interview stage id", "candidates_bad_stage_id.html", `current-interview-stage-id="n/a"`},
		{"two rows in one person table", "candidates_two_rows.html", "holds 2 candidate rows"},
		{"candidate row outside a person table", "candidates_stray_row.html", "0 person tables but 1 candidate rows"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseCandidateTable(fixture(t, tt.file))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("want ParseError, got %v", err)
			}
			if !strings.Contains(pe.What, tt.want) {
				t.Fatalf("want %q in %q", tt.want, pe.What)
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
