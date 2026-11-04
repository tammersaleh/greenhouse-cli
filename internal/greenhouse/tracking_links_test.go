package greenhouse

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseTrackingLinkModal(t *testing.T) {
	got, err := ParseTrackingLinkModal(fixture(t, "tracking_modal_ok.html"), 4712768006)
	if err != nil {
		t.Fatal(err)
	}
	want := []TrackingLinkSource{
		{ID: 4000008006, Name: "LinkedIn (Social Media)", Group: "Social Media"},
		{ID: 4000009006, Name: "Twitter", Group: "Social Media"},
		{ID: 4000010006, Name: "LinkedIn (Social Media)", Group: "Job Boards"},
		{ID: 4000011006, Name: "Example & Partners", Group: "Job Boards"},
		{ID: 4000012006, Name: "Alice’s &lt;list&gt;", Group: "Job Boards"},
		{ID: 4000013006, Name: "Referral “Campaign”", Group: "Other"},
		{ID: 4000014006, Name: "Ungrouped source"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sources:\n got %+v\nwant %+v", got, want)
	}
}

func TestParseTrackingLinkModalEmptySelect(t *testing.T) {
	got, err := ParseTrackingLinkModal(fixture(t, "tracking_modal_empty.html"), 4712768006)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("placeholder only is an empty result, got %+v", got)
	}
}

func TestParseTrackingLinkModalErrors(t *testing.T) {
	tests := []struct {
		fixture string
		post    int64
		want    string
	}{
		{"tracking_modal_missing_form.html", 4712768006, "create_tracking_link_form"},
		{"tracking_modal_other_post.html", 4712768006, "4712769006"},
		{"tracking_modal_ok.html", 4712769006, "4712768006"},
		{"tracking_modal_no_hidden.html", 4712768006, "greenhouse_job_application_id"},
		{"tracking_modal_no_select.html", 4712768006, "tracking_link_source_id"},
		{"tracking_modal_bad_value.html", 4712768006, "linkedin"},
		{"tracking_modal_duplicate.html", 4712768006, "4000008006"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			got, err := ParseTrackingLinkModal(fixture(t, tt.fixture), tt.post)
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("want ParseError, got sources=%+v err=%v", got, err)
			}
			if !strings.Contains(pe.What, tt.want) {
				t.Fatalf("error %q should mention %q", pe.What, tt.want)
			}
		})
	}
	if _, err := ParseTrackingLinkModal([]byte("<html><body>Not Found</body></html>"), 1); err == nil {
		t.Fatal("a page without the form must be a ParseError")
	}
}

func TestTrackingLinkSourceRows(t *testing.T) {
	rows := NewTrackingLinkSourceRows("4712768006", 4712768006, []TrackingLinkSource{{ID: 4000008006, Name: "LinkedIn", Group: "Social Media"}})
	want := []TrackingLinkSourceRow{{Input: "4712768006", JobPostID: 4712768006, SourceID: 4000008006, Name: "LinkedIn", Group: "Social Media"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows %+v", rows)
	}
	if got := TrackingLinkModalPath(4712768006); got != "/sourcing/tracking_links/new?greenhouse_job_application_id=4712768006" {
		t.Fatal(got)
	}
}

func TestTrackingLinkForm(t *testing.T) {
	nobody := TrackingLinkForm(4712768006, 4000008006, nil)
	if nobody.Encode() != "greenhouse_job_application_id=4712768006&source_id=4000008006&user_id=" {
		t.Fatalf("nobody: %q", nobody.Encode())
	}
	if v, ok := nobody["user_id"]; !ok || len(v) != 1 || v[0] != "" {
		t.Fatalf("user_id must be present and empty: %v", nobody)
	}
	me := TrackingLinkForm(4712768006, 4000008006, ptr(4321709006))
	if me.Get("user_id") != "4321709006" || len(me) != 3 {
		t.Fatalf("credited: %v", me)
	}
}

func TestTrackingLinkToken(t *testing.T) {
	ok := map[string]string{
		"https://grnh.se/9ioi4o5z6us": "9ioi4o5z6us",
		"https://GRNH.SE/abc":         "abc",
	}
	for raw, want := range ok {
		got, err := TrackingLinkToken(raw)
		if err != nil || got != want {
			t.Errorf("%s: got %q %v, want %q", raw, got, err, want)
		}
	}
	bad := []string{
		"", "9ioi4o5z6us", "http://grnh.se/abc", "https://evil.example.com/abc", "https://grnh.se.example.com/abc",
		"https://grnh.se/", "https://grnh.se", "https://grnh.se/abc/def", "https://grnh.se/abc/", "https://grnh.se/abc?x=1",
		"https://grnh.se/abc?", "https://grnh.se/abc#frag", "https://user@grnh.se/abc", "https://grnh.se:8443/abc", "://nope",
		"https://grnh.se/%20", "https://grnh.se/a%0Ab", "https://grnh.se/a%2Fb", "https://grnh.se/a.b", "https://grnh.se/ünï",
	}
	for _, raw := range bad {
		got, err := TrackingLinkToken(raw)
		if err == nil {
			t.Errorf("%q accepted as %q", raw, got)
			continue
		}
		// "https://grnh.se" and "https://grnh.se/" are prefixes of the
		// template the error names; every other rejected value must be absent.
		if raw != "" && !strings.HasPrefix("https://grnh.se/<token>", raw) && strings.Contains(err.Error(), raw) {
			t.Errorf("error repeats the rejected url: %v", err)
		}
	}
}
