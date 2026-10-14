package greenhouse

import "testing"

// testPageURL is the base the row tests build url with.
var testPageURL = NewPageURL("https://gh.example")

func TestPageURL(t *testing.T) {
	tests := []struct {
		name    string
		base    string
		wantJob string
		wantApp string
	}{
		{"plain base", "https://gh.example", "https://gh.example/sdash/4563558006", "https://gh.example/people/1001?application_id=2001"},
		{"trailing slash", "https://gh.example/", "https://gh.example/sdash/4563558006", "https://gh.example/people/1001?application_id=2001"},
		{"two trailing slashes", "https://gh.example//", "https://gh.example/sdash/4563558006", "https://gh.example/people/1001?application_id=2001"},
		{"httptest style", "http://127.0.0.1:54321", "http://127.0.0.1:54321/sdash/4563558006", "http://127.0.0.1:54321/people/1001?application_id=2001"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewPageURL(tt.base)
			if got := p.Job(4563558006); got != tt.wantJob {
				t.Errorf("Job = %q, want %q", got, tt.wantJob)
			}
			if got := p.Application(1001, 2001); got != tt.wantApp {
				t.Errorf("Application = %q, want %q", got, tt.wantApp)
			}
		})
	}
}
