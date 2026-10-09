package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func decode(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("bad JSON %q: %v", line, err)
	}
	return m
}

func TestPrintItemFieldsProjection(t *testing.T) {
	tests := []struct {
		name   string
		fields []string
		row    map[string]any
		want   map[string]any
	}{
		{
			name:   "no fields keeps everything",
			fields: nil,
			row:    map[string]any{"a": 1.0, "b": "x"},
			want:   map[string]any{"a": 1.0, "b": "x"},
		},
		{
			name:   "missing field is null, input and error survive",
			fields: []string{"a", "nope"},
			row:    map[string]any{"a": 1.0, "b": "x", "input": "i", "error": "e"},
			want:   map[string]any{"a": 1.0, "nope": nil, "input": "i", "error": "e"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			p := &Printer{Out: &out, Err: &bytes.Buffer{}, Fields: tt.fields}
			if err := p.PrintItem(tt.row); err != nil {
				t.Fatal(err)
			}
			got := decode(t, strings.TrimSpace(out.String()))
			if len(got) != len(tt.want) {
				t.Fatalf("got %v want %v", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("%s: got %v want %v", k, got[k], v)
				}
			}
		})
	}
}

func TestEnrichTimestamps(t *testing.T) {
	tests := []struct {
		name    string
		row     map[string]any
		wantKey string
		want    any
	}{
		{"epoch seconds", map[string]any{"created_at": 1700000000.0}, "created_at_iso", "2023-11-14T22:13:20Z"},
		{"epoch millis", map[string]any{"fulfilled_at": 1700000000000.0}, "fulfilled_at_iso", "2023-11-14T22:13:20Z"},
		{"rfc3339 untouched", map[string]any{"created_at": "2026-09-22T02:16:48.412Z"}, "created_at_iso", nil},
		{"nested", map[string]any{"request": map[string]any{"created_at": 1700000000.0}}, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			p := &Printer{Out: &out, Err: &bytes.Buffer{}}
			if err := p.PrintItem(tt.row); err != nil {
				t.Fatal(err)
			}
			got := decode(t, strings.TrimSpace(out.String()))
			if tt.name == "nested" {
				inner := got["request"].(map[string]any)
				if inner["created_at_iso"] != "2023-11-14T22:13:20Z" {
					t.Fatalf("nested enrichment missing: %v", inner)
				}
				return
			}
			if got[tt.wantKey] != tt.want {
				t.Errorf("%s = %v, want %v", tt.wantKey, got[tt.wantKey], tt.want)
			}
		})
	}
}

func TestPrintMetaAndQuiet(t *testing.T) {
	var out, errw bytes.Buffer
	p := &Printer{Out: &out, Err: &errw}
	if err := p.PrintMeta(Meta{HasMore: true, NextCursor: "c", ErrorCount: 2, Error: "rate_limited"}); err != nil {
		t.Fatal(err)
	}
	want := `{"_meta":{"has_more":true,"next_cursor":"c","error_count":2,"error":"rate_limited"}}` + "\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}

	out.Reset()
	q := &Printer{Out: &out, Err: &errw, Quiet: true}
	_ = q.PrintItem(map[string]any{"a": 1})
	_ = q.PrintMeta(Meta{})
	if out.Len() != 0 {
		t.Fatalf("quiet printer wrote %q", out.String())
	}
	if err := q.PrintError(&Error{Err: "boom", Code: ExitGeneral}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errw.String(), `"error":"boom"`) {
		t.Fatalf("stderr = %q", errw.String())
	}
}

func TestErrorAsItem(t *testing.T) {
	e := &Error{Err: "user_not_found", Detail: "d", Hint: "h", Input: "x", Code: ExitGeneral}
	got := e.AsItem()
	for k, v := range map[string]any{"error": "user_not_found", "detail": "d", "hint": "h", "input": "x"} {
		if got[k] != v {
			t.Errorf("%s = %v want %v", k, got[k], v)
		}
	}
	if _, ok := (&Error{Err: "e"}).AsItem()["input"]; ok {
		t.Error("empty input must be omitted")
	}
}

func TestPrintItemLeadKeys(t *testing.T) {
	row := map[string]any{
		"b":         "x",
		"a":         1,
		"saved_at":  1758585600,
		"logged_in": true,
		"nested":    map[string]any{"z": 1, "y": "<&>"},
	}
	tests := []struct {
		name   string
		fields []string
		lead   []string
		want   string
	}{
		{
			name: "no lead keys sorts everything",
			want: `{"a":1,"b":"x","logged_in":true,"nested":{"y":"\u003c\u0026\u003e","z":1},"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name: "lead key first, rest sorted, enrichment kept",
			lead: []string{"logged_in"},
			want: `{"logged_in":true,"a":1,"b":"x","nested":{"y":"\u003c\u0026\u003e","z":1},"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name: "lead keys keep their given order",
			lead: []string{"logged_in", "b"},
			want: `{"logged_in":true,"b":"x","a":1,"nested":{"y":"\u003c\u0026\u003e","z":1},"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name: "lead key absent from the row is skipped",
			lead: []string{"nope", "logged_in"},
			want: `{"logged_in":true,"a":1,"b":"x","nested":{"y":"\u003c\u0026\u003e","z":1},"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name: "duplicate lead key prints once",
			lead: []string{"logged_in", "logged_in"},
			want: `{"logged_in":true,"a":1,"b":"x","nested":{"y":"\u003c\u0026\u003e","z":1},"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name: "every lead key absent matches the sorted encoding",
			lead: []string{"nope"},
			want: `{"a":1,"b":"x","logged_in":true,"nested":{"y":"\u003c\u0026\u003e","z":1},"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name:   "fields projection drops an unselected lead key",
			fields: []string{"b", "a"},
			lead:   []string{"logged_in"},
			want:   `{"a":1,"b":"x"}`,
		},
		{
			name:   "fields projection keeps a selected lead key first",
			fields: []string{"saved_at", "logged_in", "nope"},
			lead:   []string{"logged_in"},
			want:   `{"logged_in":true,"nope":null,"saved_at":1758585600,"saved_at_iso":"2025-09-23T00:00:00Z"}`,
		},
		{
			name:   "nil value encodes as null after the lead key",
			fields: []string{"a", "logged_in", "nope"},
			lead:   []string{"nope"},
			want:   `{"nope":null,"a":1,"logged_in":true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			p := &Printer{Out: &out, Err: &bytes.Buffer{}, Fields: tt.fields}
			if err := p.PrintItem(row, tt.lead...); err != nil {
				t.Fatal(err)
			}
			if got := out.String(); got != tt.want+"\n" {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
