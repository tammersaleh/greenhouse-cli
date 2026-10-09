// Package output implements the JSONL contract shared with slack-cli and
// confluence-cli: one JSON object per data row, a _meta trailer, and
// structured errors on stderr carrying an exit code.
package output

import (
	"bytes"
	"encoding/json"
	"io"
	"sort"
	"strings"
)

const (
	ExitSuccess   = 0
	ExitGeneral   = 1
	ExitAuth      = 2
	ExitRateLimit = 3
	ExitNetwork   = 4
)

// Error is a structured CLI error. Err is a stable snake_case code that
// consumers branch on; Detail carries the human text; Hint names a concrete
// recovery command.
type Error struct {
	Err      string `json:"error"`
	Detail   string `json:"detail,omitempty"`
	Hint     string `json:"hint,omitempty"`
	Input    string `json:"input,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Code     int    `json:"-"`
}

func (e *Error) Error() string { return e.Err }

// AsItem flattens the Error for inline emission from bulk commands.
func (e *Error) AsItem() map[string]any {
	m := map[string]any{"error": e.Err}
	if e.Input != "" {
		m["input"] = e.Input
	}
	if e.Detail != "" {
		m["detail"] = e.Detail
	}
	if e.Hint != "" {
		m["hint"] = e.Hint
	}
	return m
}

// ExitError carries an exit code without printing anything: the per-item
// errors are already on stdout.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return "exit" }

// Meta is the _meta trailer. Error set means the rows above are a partial
// result; NextCursor is then the page to resume from, if the server accepted
// the cursor that failed.
type Meta struct {
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor,omitempty"`
	ErrorCount int    `json:"error_count,omitempty"`
	Error      string `json:"error,omitempty"`
}

type metaWrapper struct {
	Meta Meta `json:"_meta"`
}

// Printer writes JSONL rows to Out and errors to Err.
type Printer struct {
	Out    io.Writer
	Err    io.Writer
	Quiet  bool
	Fields []string
}

// PrintItem writes one row: field projection first, then timestamp
// enrichment, so enrichment siblings survive --fields. Keys named in lead
// print first, in the order given; every other key follows sorted. A lead key
// the row lacks, or that --fields dropped, is skipped.
func (p *Printer) PrintItem(v any, lead ...string) error {
	if p.Quiet {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		raw = append(raw, '\n')
		_, err := p.Out.Write(raw)
		return err
	}
	m = filterFields(m, p.Fields)
	enrichTimestamps(m)
	out, err := marshalLead(m, lead)
	if err != nil {
		return err
	}
	out = append(out, '\n')
	_, err = p.Out.Write(out)
	return err
}

// marshalLead encodes m like json.Marshal, except that the keys in lead come
// first.
func marshalLead(m map[string]any, lead []string) ([]byte, error) {
	if len(lead) == 0 {
		return json.Marshal(m)
	}
	keys := make([]string, 0, len(m))
	seen := make(map[string]bool, len(lead))
	for _, k := range lead {
		if _, ok := m[k]; ok && !seen[k] {
			keys = append(keys, k)
			seen[k] = true
		}
	}
	rest := make([]string, 0, len(m))
	for k := range m {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	keys = append(keys, rest...)

	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(m[k])
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// PrintMeta writes the trailer.
func (p *Printer) PrintMeta(meta Meta) error {
	if p.Quiet {
		return nil
	}
	out, err := json.Marshal(metaWrapper{Meta: meta})
	if err != nil {
		return err
	}
	out = append(out, '\n')
	_, err = p.Out.Write(out)
	return err
}

// PrintError writes e to stderr. Not affected by Quiet.
func (p *Printer) PrintError(e *Error) error {
	return json.NewEncoder(p.Err).Encode(e)
}

// alwaysKeptFields survive --fields. "input" is the bulk-command echo and the
// error markers are a row's only signal that it is incomplete.
var alwaysKeptFields = map[string]bool{"input": true, "error": true}

// filterFields keeps only fields. A requested field the row lacks becomes
// null so a consumer sees the key it asked for.
func filterFields(m map[string]any, fields []string) map[string]any {
	if len(fields) == 0 {
		return m
	}
	out := make(map[string]any, len(fields)+len(alwaysKeptFields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if v, ok := m[f]; ok {
			out[f] = v
		} else {
			out[f] = nil
		}
	}
	for f := range alwaysKeptFields {
		if v, ok := m[f]; ok {
			out[f] = v
		}
	}
	return out
}
