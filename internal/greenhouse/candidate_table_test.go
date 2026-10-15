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
		{PersonID: 1002, ApplicationID: 2002, InterviewStageID: ptr(7002), Name: "Bob Brown", Company: "Example Labs", Stage: "Preliminary Phone Screen", StatusText: "Interview scheduled", Job: "Example Engineer"},
		{PersonID: 1003, ApplicationID: 2003, Name: "Carol Chen", Stage: "Offer"},
		{PersonID: 1004, ApplicationID: 2004, InterviewStageID: ptr(7004), Name: "Dan Dole", Stage: "Preliminary Phone Screen", StatusText: "Needs decision"},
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

// Prospects share the list: a table.person whose row lacks the candidate
// class and whose p.job reads "Prospect: <job>". They are skipped, linked or
// not, and never counted as rows.
func TestParseCandidateTableSkipsProspects(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_prospect.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{
		{PersonID: 1001, ApplicationID: 2001, InterviewStageID: ptr(7001), Name: "Alice Adams", Company: "Example Corp", Stage: "Application Review", StatusText: "Awaiting review"},
		{PersonID: 1004, ApplicationID: 2004, Name: "Dan Dole", Stage: "Offer", StatusText: "Pending", Job: "Prospect: Example Engineer"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got.Rows, want)
	}
}

// A candidate row without a person link takes its ids from the table
// attributes. The name is the p.name text without its job-tag spans, or
// the cell text without p.title when there is no p.name.
func TestParseCandidateTableLinklessRow(t *testing.T) {
	got, err := ParseCandidateTable(fixture(t, "candidates_no_link.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{
		{PersonID: 1001, ApplicationID: 2001, InterviewStageID: ptr(7001), Name: "Alice (Ally) Adams", Company: "Example Corp"},
		{PersonID: 1002, ApplicationID: 2002, InterviewStageID: ptr(7002), Name: "Bob Brown", Company: "Example Labs", Stage: "Hiring Manager Review", StatusText: "Needs decision"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got.Rows, want)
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
		{"person table without a candidate row or p.job", "candidates_rowless.html", "person table without a candidate row"},
		{"person table without a candidate row and a non-prospect p.job", "candidates_rowless_job.html", "person table without a candidate row"},
		{"candidate row without a person-info-column cell", "candidates_no_cell.html", "without a person-info-column cell"},
		{"person cells outside person tables", "candidates_cells_only.html", "2 person cells outside person tables"},
		{"linkless row without table ids", "candidates_no_link_no_ids.html", "candidate row without a person link or table ids"},
		{"linkless row with a non-numeric table id", "candidates_no_link_bad_ids.html", `person="n/a" is not numeric`},
		{"application attribute disagrees with the link", "candidates_mismatch.html", `application="2999" disagrees`},
		{"person attribute disagrees with the link", "candidates_mismatch_person.html", `person="1999" disagrees`},
		{"non-numeric interview stage id", "candidates_bad_stage_id.html", `current-interview-stage-id="n/a"`},
		{"two rows in one person table", "candidates_two_rows.html", "holds 2 candidate rows"},
		{"candidate row outside a person table", "candidates_stray_row.html", "1 candidate rows outside person tables"},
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

func TestSplitStatusText(t *testing.T) {
	for _, tt := range []struct{ in, stage, status string }{
		{"Application Review·Awaiting review", "Application Review", "Awaiting review"},
		{"Needs decision in Preliminary Phone Screen", "Preliminary Phone Screen", "Needs decision"},
		{"Needs decision in Hiring Manager Review", "Hiring Manager Review", "Needs decision"},
		{"Offer", "Offer", ""},
		{"Needs decision in Offer·Pending", "Needs decision in Offer", "Pending"},
		{"Needs decision in", "Needs decision in", ""},
		{"Needs decision in ", "Needs decision in", ""},
		{"", "", ""},
	} {
		stage, status := splitStatusText(tt.in, false)
		if stage != tt.stage || status != tt.status {
			t.Errorf("splitStatusText(%q) = %q, %q; want %q, %q", tt.in, stage, status, tt.stage, tt.status)
		}
	}
	for _, tt := range []struct{ in, stage, status string }{
		{"Rejected Sep 30, 2026·Offer", "Offer", "Rejected Sep 30, 2026"},
		{"Rejected", "", "Rejected"},
		{"Needs decision in Offer", "Offer", "Needs decision"},
	} {
		stage, status := splitStatusText(tt.in, true)
		if stage != tt.stage || status != tt.status {
			t.Errorf("splitStatusText(%q, statusFirst) = %q, %q; want %q, %q", tt.in, stage, status, tt.stage, tt.status)
		}
	}
}
