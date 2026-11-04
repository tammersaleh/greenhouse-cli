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
		{ID: 4000012006, Name: "Tammer’s &lt;list&gt;", Group: "Job Boards"},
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
