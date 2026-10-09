package greenhouse

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestReactProps(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		class   string
		want    string
		wantErr bool
	}{
		{"happy path", "react_ok.html", "ApplicationReview.Wrapper", `{"hiring_plan":{"id":4563558006},"applications":[{"url":"/applications/review/app_review/101"},{"url":"/applications/review/app_review/102"}],"totalApplicationsWithFilter":2}`, false},
		{"decoy component by exact class", "react_ok.html", "Header.Nav", `{"decoy":true}`, false},
		{"reordered attributes, uppercase tag, entities decoded once", "react_escaped.html", "ApplicationReview.Wrapper", `{"name":"Alice \"Ace\" Adams & Co &lt;b&gt; café 🌱","applications":[]}`, false},
		{"missing component", "react_missing.html", "ApplicationReview.Wrapper", "", true},
		{"prefix of a class is not a match", "react_missing.html", "ApplicationReview", "", true},
		{"props are not json", "react_bad_json.html", "ApplicationReview.Wrapper", "", true},
		{"empty body", "", "ApplicationReview.Wrapper", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body []byte
			if tt.file != "" {
				body = fixture(t, tt.file)
			}
			got, err := ReactProps(body, tt.class)
			if tt.wantErr {
				var pe *ParseError
				if !errors.As(err, &pe) {
					t.Fatalf("got %s, %v; want ParseError", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("got %s\nwant %s", got, tt.want)
			}
			if !json.Valid(got) {
				t.Fatal("not valid json")
			}
		})
	}
}
