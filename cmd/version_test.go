package cmd

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	bi := func(v string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: v}}, true
		}
	}
	none := func() (*debug.BuildInfo, bool) { return nil, false }
	tests := []struct {
		name   string
		ldflag string
		info   func() (*debug.BuildInfo, bool)
		want   string
	}{
		{"ldflag wins", "1.2.3", bi("v9.9.9"), "1.2.3"},
		{"go install sets module version", "dev", bi("v1.0.0"), "v1.0.0"},
		{"go build from source", "dev", bi("(devel)"), "dev"},
		{"no build info", "dev", none, "dev"},
		{"empty ldflag falls back", "", bi("v1.0.0"), "v1.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveVersion(tt.ldflag, tt.info); got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}
