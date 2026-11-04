package greenhouse

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseJobPosts(t *testing.T) {
	got, err := ParseJobPosts(fixture(t, "job_posts_ok.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []JobPost{
		{ID: 4712768006, Title: "Example Engineer", Internal: false, Live: true, Primary: true, TrackingLinksSupported: true,
			Location: "Petaluma, CA / Remote, US", FirstPublished: "09/14/2026", JobBoardID: ptr(4002165006), JobBoard: strPtr("Example Corp")},
		{ID: 4712769006, Title: "Example Engineer", Internal: true, Live: true, Primary: false, TrackingLinksSupported: false,
			JobBoardID: ptr(4002166006), JobBoard: strPtr("Example Corp Internal")},
		{ID: 4712770006, Title: "Example Engineer (Draft)", Internal: false, Live: false, Primary: false,
			Location: "Remote", FirstPublished: "not a date"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("posts:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseJobPostsEscaped(t *testing.T) {
	got, err := ParseJobPosts(fixture(t, "job_posts_escaped.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := []JobPost{{
		ID: 4712768006, Title: "R&D &lt;Lead&gt; “Staff” Engineer", Live: true, Primary: true, TrackingLinksSupported: true,
		Location: "São Paulo, BR", FirstPublished: "01/02/2026", JobBoardID: ptr(4002165006), JobBoard: strPtr("Example & Sons &lt;Ltd&gt;"),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("posts:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseJobPostsEmpty(t *testing.T) {
	got, err := ParseJobPosts(fixture(t, "job_posts_empty.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("want no posts, got %+v", got)
	}
}

func TestParseJobPostsErrors(t *testing.T) {
	tests := []struct {
		fixture string
		want    string
	}{
		{"job_posts_missing.html", "job_applications"},
		{"job_posts_modal_mismatch.html", "4712769006"},
		{"job_posts_bad_id.html", "abc"},
		{"job_posts_bad_board.html", "company"},
		{"job_posts_duplicate.html", "4712768006"},
		{"job_posts_both_classes.html", "internal and external"},
		{"job_posts_neither_class.html", "internal nor external"},
		{"job_posts_no_radio.html", "primary_post"},
		{"job_posts_no_title.html", "job-application-title"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			posts, err := ParseJobPosts(fixture(t, tt.fixture))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("want ParseError, got posts=%+v err=%v", posts, err)
			}
			if !strings.Contains(pe.What, tt.want) {
				t.Fatalf("error %q should mention %q", pe.What, tt.want)
			}
		})
	}
	if _, err := ParseJobPosts([]byte("")); err == nil {
		t.Fatal("empty body must be a ParseError")
	}
}

func TestNewJobPostRows(t *testing.T) {
	pages := NewPageURL("https://gh.example.com/")
	posts := []JobPost{
		{ID: 4712768006, Title: "Example Engineer", Live: true, Primary: true, TrackingLinksSupported: true,
			Location: "Remote", FirstPublished: "09/14/2026", JobBoardID: ptr(4002165006), JobBoard: strPtr("Example Corp")},
		{ID: 4712769006, Title: "Example Engineer", Internal: true, Live: true},
		{ID: 4712770006, Title: "Draft", FirstPublished: "soon"},
	}
	rows := NewJobPostRows("4563558006", 4563558006, posts, pages)
	want := []JobPostRow{
		{Input: "4563558006", JobID: 4563558006, JobPostID: 4712768006, Title: "Example Engineer", Live: true, Primary: true,
			TrackingLinksSupported: true, Location: "Remote", FirstPublishedAt: strPtr("09/14/2026"), FirstPublishedAtISO: "2026-09-14",
			JobBoardID: ptr(4002165006), JobBoard: strPtr("Example Corp"), URL: "https://gh.example.com/plans/4563558006/jobapp"},
		{Input: "4563558006", JobID: 4563558006, JobPostID: 4712769006, Title: "Example Engineer", Internal: true, Live: true,
			URL: "https://gh.example.com/plans/4563558006/jobapp"},
		{Input: "4563558006", JobID: 4563558006, JobPostID: 4712770006, Title: "Draft", FirstPublishedAt: strPtr("soon"),
			URL: "https://gh.example.com/plans/4563558006/jobapp"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", rows, want)
	}
}

func TestJobPostsPath(t *testing.T) {
	if got := JobPostsPath(4563558006); got != "/plans/4563558006/jobapp" {
		t.Fatal(got)
	}
	if got := NewPageURL("https://gh.example.com").JobPosts(4563558006); got != "https://gh.example.com/plans/4563558006/jobapp" {
		t.Fatal(got)
	}
}

func strPtr(s string) *string { return &s }
