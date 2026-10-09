package greenhouse

import (
	"encoding/json"
	"testing"
)

func TestBodyText(t *testing.T) {
	tests := []struct {
		name string
		html string
		want string
	}{
		{"plain", "hello", "hello"},
		{"inline tags", "<b>strong</b> and <i>soft</i>", "strong and soft"},
		{"entities", "Tom &amp; Jerry &lt;3 &quot;quoted&quot; &#39;x&#39;", `Tom & Jerry <3 "quoted" 'x'`},
		{"nbsp", "a&nbsp;b", "a b"},
		{"paragraphs", "<p>one</p><p>two</p>", "one\ntwo"},
		{"br", "one<br>two<br/>three", "one\ntwo\nthree"},
		{"list", "<ul><li>a</li><li>b</li></ul>", "a\nb"},
		{"div nesting", "<div><div>a</div><div>b</div></div>", "a\nb"},
		{"headings", "<h2>Title</h2>text", "Title\ntext"},
		{"collapses blank lines", "<p>a</p><br><br><p></p><p>b</p>", "a\nb"},
		{"trims line whitespace", "<p>  a  </p>\n\n  <p> b </p>", "a\nb"},
		{"source newlines are spaces", "<p>foo\nbar   baz</p>", "foo bar baz"},
		{"plain text keeps newlines", "line one\n\nline two &amp; more", "line one\nline two & more"},
		{"plain text with a stray less-than", "a < b\nc", "a < b\nc"},
		{"pre keeps newlines", "<p>intro</p><pre>x = 1\ny = 2</pre><p>outro</p>", "intro\nx = 1\ny = 2\noutro"},
		{"table cells", "<table><tr><td>a</td><td>b</td></tr><tr><th>c</th></tr></table>", "a b\nc"},
		{"drops script and style", "<style>p{}</style><p>a</p><script>x()</script>", "a"},
		{"empty", "", ""},
		{"only tags", "<p></p><div></div>", ""},
		{"double escaped stays single decoded", "&amp;lt;b&amp;gt;", "&lt;b&gt;"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BodyText(tt.html); got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}

func TestStripPaths(t *testing.T) {
	in := json.RawMessage(`{
		"name":"Example Corp","edit_path":"/x","downloadUrl":"/y","previewUrl":"/z","view_url":"/w",
		"url":"https://example.com","nested":{"keep":1,"delete_path":"/d","list":[{"a":1,"skip_path":"/s"},"str",null]},
		"items":[[{"inner_url":"/i","ok":true}]]
	}`)
	var v any
	if err := json.Unmarshal(in, &v); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(StripPaths(v))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"items":[[{"ok":true}]],"name":"Example Corp","nested":{"keep":1,"list":[{"a":1},"str",null]},"url":"https://example.com"}`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestStripPathsNilAndScalars(t *testing.T) {
	if got := StripPaths(nil); got != nil {
		t.Fatalf("nil: %v", got)
	}
	if got := StripPaths("s"); got != "s" {
		t.Fatalf("string: %v", got)
	}
	if got := StripPaths(float64(3)); got != float64(3) {
		t.Fatalf("number: %v", got)
	}
}

func TestHumanDateISO(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"September 14, 2026", "2026-09-14"},
		{"March 3, 2025", "2025-03-03"},
		{"  March 3, 2025 ", "2025-03-03"},
		{"2026-09-14", ""},
		{"Sept 14, 2026", ""},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := HumanDateISO(tt.in)
			if ok != (tt.want != "") || got != tt.want {
				t.Fatalf("got %q,%v want %q", got, ok, tt.want)
			}
		})
	}
}
