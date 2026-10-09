package greenhouse

import (
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// blockElements end a line of body_text when they open or close.
var blockElements = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Br: true, atom.Li: true, atom.Ul: true, atom.Ol: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Tr: true, atom.Table: true, atom.Blockquote: true, atom.Pre: true, atom.Hr: true,
	atom.Section: true, atom.Article: true, atom.Header: true, atom.Footer: true, atom.Dd: true, atom.Dt: true,
}

// cellElements separate their contents with a space, like a rendered row.
var cellElements = map[atom.Atom]bool{atom.Td: true, atom.Th: true}

// BodyText renders an HTML fragment as plain text: tags stripped, entities
// decoded once by the tokenizer, runs of whitespace collapsed to one space
// (as HTML renders them), block elements separated by newlines, table cells
// by spaces, each line trimmed, blank lines dropped. script and style
// contents are omitted.
func BodyText(fragment string) string {
	if fragment == "" {
		return ""
	}
	if !hasTag(fragment) {
		// Plain text: its own line breaks are the layout.
		return collapseLines(html.UnescapeString(fragment))
	}
	z := html.NewTokenizer(strings.NewReader(fragment))
	var b strings.Builder
	skip, pre := 0, 0
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return collapseLines(b.String())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			a := atom.Lookup(name)
			if a == atom.Script || a == atom.Style {
				switch tt {
				case html.StartTagToken:
					skip++
				case html.EndTagToken:
					if skip > 0 {
						skip--
					}
				}
				continue
			}
			if a == atom.Pre {
				switch tt {
				case html.StartTagToken:
					pre++
				case html.EndTagToken:
					if pre > 0 {
						pre--
					}
				}
			}
			switch {
			case blockElements[a]:
				b.WriteByte('\n')
			case cellElements[a]:
				b.WriteByte(' ')
			}
		case html.TextToken:
			if skip > 0 {
				continue
			}
			if pre > 0 {
				// Preformatted: line breaks are content.
				b.WriteString(strings.ReplaceAll(string(z.Text()), "\u00a0", " "))
				continue
			}
			b.WriteString(collapseSpace(string(z.Text())))
		}
	}
}

// collapseSpace folds every run of whitespace (including nbsp) into one
// space, keeping a leading or trailing one so adjacent inline text stays
// separated.
func collapseSpace(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range s {
		if isSpace(r) {
			inSpace = true
			continue
		}
		if inSpace && b.Len() > 0 {
			b.WriteByte(' ')
		}
		inSpace = false
		b.WriteRune(r)
	}
	if inSpace && b.Len() > 0 {
		b.WriteByte(' ')
	}
	if s != "" && isSpace([]rune(s)[0]) {
		return " " + b.String()
	}
	return b.String()
}

// hasTag reports whether s contains something the tokenizer would read as
// a tag: '<' followed by a letter, '/', or '!'.
func hasTag(s string) bool {
	for i := strings.IndexByte(s, '<'); i >= 0 && i+1 < len(s); i = strings.IndexByte(s, '<') {
		c := s[i+1]
		if c == '/' || c == '!' || (c|0x20 >= 'a' && c|0x20 <= 'z') {
			return true
		}
		s = s[i+1:]
	}
	return false
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u00a0'
}

// collapseLines trims each line, folds inner runs of spaces, and drops
// blank lines.
func collapseLines(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// StripPaths returns a copy of a decoded JSON value with every object key
// ending in _path, _url, Path, or Url removed, at any depth. Raw server
// objects passed through to output go through it so no access-granting link
// (resume downloads, edit forms) leaks.
func StripPaths(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, child := range val {
			if isPathKey(k) {
				continue
			}
			out[k] = StripPaths(child)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = StripPaths(item)
		}
		return out
	default:
		return v
	}
}

func isPathKey(k string) bool {
	return strings.HasSuffix(k, "_path") || strings.HasSuffix(k, "_url") ||
		strings.HasSuffix(k, "Path") || strings.HasSuffix(k, "Url")
}

// humanDateLayout is how Greenhouse renders dates in the application
// details ("September 14, 2026").
const humanDateLayout = "January 2, 2006"

// HumanDateISO parses a Greenhouse human date into YYYY-MM-DD. ok is false
// when the value is not in that form; the caller then emits no *_iso.
func HumanDateISO(s string) (string, bool) {
	t, err := time.Parse(humanDateLayout, strings.TrimSpace(s))
	if err != nil {
		return "", false
	}
	return t.Format("2006-01-02"), true
}
