package greenhouse

import (
	"bytes"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Candidate is one row of a server-rendered candidate list.
// InterviewStageID is the table's current-interview-stage-id, nil when the
// attribute is absent.
type Candidate struct {
	PersonID         int64
	ApplicationID    int64
	InterviewStageID *int64
	Name             string
	Company          string
	Stage            string
	StatusText       string
	Job              string
}

// CandidateTable is a parsed candidate list page: its rows and the page
// numbers its pagination links point at. Continuation is decided from
// Pages, never from len(Rows).
type CandidateTable struct {
	Rows  []Candidate
	Pages []int
}

// HasPageAfter reports whether the pagination links name a page beyond n.
func HasPageAfter(pages []int, n int) bool {
	for _, p := range pages {
		if p > n {
			return true
		}
	}
	return false
}

// stageSeparator splits the status cell "<Stage> · <status text>" (active
// rows) or "<status text> · <Stage>" (rejected and hired rows).
const stageSeparator = "·"

// needsDecisionStatus is the one separatorless status form seen live
// (2026-10-15, 50 rows across 14 jobs): "Needs decision in <Stage>" as
// plain text in div.status with no anchor and no separator.
const (
	needsDecisionStatus = "Needs decision"
	needsDecisionPrefix = needsDecisionStatus + " in "
)

// prospectJobPrefix marks a prospect's table.person: p.job reads
// "Prospect: <job name>" instead of being empty.
const prospectJobPrefix = "Prospect:"

// ParseCandidateTable parses /plans/<job>/candidates and /people pages.
//
// The list is one header table (tr.table-header) followed by one
// table.person per candidate, each holding a single tr.candidate. The page
// is recognized by the header table; without one it is a ParseError. A
// header table with no table.person is an empty result.
//
// Prospects (people on the job without an application) share the list as a
// table.person whose row lacks the candidate class and whose p.job starts
// with "Prospect:"; those are skipped. Any other table.person without a
// tr.candidate, more than one tr.candidate in a table, a tr.candidate or
// td.person-info-column outside a table.person, non-numeric ids, or table
// attributes that disagree with the person link is a ParseError rather than
// an empty result.
func ParseCandidateTable(body []byte) (*CandidateTable, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, &ParseError{What: "candidate page is not HTML: " + err.Error()}
	}
	if first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Tr && hasClassAttr("table-header")(n) }) == nil {
		return nil, &ParseError{What: "no candidate list (no tr.table-header) in page"}
	}
	isTable := func(n *html.Node) bool { return n.DataAtom == atom.Table && hasClassAttr("person")(n) }
	isRow := func(n *html.Node) bool { return n.DataAtom == atom.Tr && hasClassAttr("candidate")(n) }
	isCell := func(n *html.Node) bool { return n.DataAtom == atom.Td && hasClassAttr("person-info-column")(n) }
	tables := findAll(doc, isTable)
	inTable := map[*html.Node]bool{}
	for _, table := range tables {
		for _, n := range findAll(table, func(n *html.Node) bool { return isRow(n) || isCell(n) }) {
			inTable[n] = true
		}
	}
	for _, check := range []struct {
		what  string
		match func(*html.Node) bool
	}{{"candidate rows", isRow}, {"person cells", isCell}} {
		stray := 0
		for _, n := range findAll(doc, check.match) {
			if !inTable[n] {
				stray++
			}
		}
		if stray > 0 {
			return nil, &ParseError{What: fmt.Sprintf("candidate list has %d %s outside person tables", stray, check.what)}
		}
	}
	out := &CandidateTable{Rows: []Candidate{}}
	for _, table := range tables {
		rows := findAll(table, isRow)
		switch {
		case len(rows) == 1:
		case len(rows) == 0 && isProspect(table):
			continue
		case len(rows) == 0:
			return nil, &ParseError{What: "person table without a candidate row"}
		default:
			return nil, &ParseError{What: fmt.Sprintf("person table holds %d candidate rows, want 1", len(rows))}
		}
		c, err := parseCandidateRow(table, rows[0])
		if err != nil {
			return nil, err
		}
		out.Rows = append(out.Rows, c)
	}
	seen := map[int]bool{}
	for _, a := range findAll(doc, func(n *html.Node) bool { return n.DataAtom == atom.A }) {
		label := attr(a, "aria-label")
		rest, ok := strings.CutPrefix(label, "Page ")
		if !ok {
			continue
		}
		if p, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && !seen[p] {
			seen[p] = true
			out.Pages = append(out.Pages, p)
		}
	}
	sort.Ints(out.Pages)
	return out, nil
}

// isProspect reports whether a table.person is a prospect entry: its p.job
// reads "Prospect: <job>". Live (2026-10-15) those tables also carry empty
// current-interview-stage-id and candidate_hiring_plan attributes and a
// div.status of "Uncategorized Prospects", with or without a person link.
func isProspect(table *html.Node) bool {
	p := first(table, func(n *html.Node) bool { return n.DataAtom == atom.P && hasClassAttr("job")(n) })
	return p != nil && strings.HasPrefix(text(p), prospectJobPrefix)
}

func parseCandidateRow(table, tr *html.Node) (Candidate, error) {
	var c Candidate
	person := first(tr, hasClassAttr("person-info-column"))
	if person == nil {
		return c, &ParseError{What: "candidate row without a person-info-column cell"}
	}
	link := first(person, func(n *html.Node) bool { return n.DataAtom == atom.A && attr(n, "href") != "" })
	if link != nil {
		pid, aid, err := personLinkIDs(attr(link, "href"))
		if err != nil {
			return c, err
		}
		c.PersonID, c.ApplicationID = pid, aid
		for _, check := range []struct {
			key  string
			want int64
		}{{"person", pid}, {"application", aid}} {
			if v := attr(table, check.key); v != "" {
				if got, err := strconv.ParseInt(v, 10, 64); err != nil || got != check.want {
					return c, &ParseError{What: fmt.Sprintf("person table %s=%q disagrees with the person link (%d)", check.key, v, check.want)}
				}
			}
		}
		c.Name = text(link)
	} else {
		// Seen live 2026-10-15 (one row on one job): the name is plain text in
		// p.name followed by span.job-tag labels, and the table attributes
		// are the only source of ids.
		if attr(table, "person") == "" || attr(table, "application") == "" {
			return c, &ParseError{What: "candidate row without a person link or table ids"}
		}
		for _, f := range []struct {
			key string
			dst *int64
		}{{"person", &c.PersonID}, {"application", &c.ApplicationID}} {
			v := attr(table, f.key)
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return c, &ParseError{What: fmt.Sprintf("person table %s=%q is not numeric", f.key, v)}
			}
			*f.dst = id
		}
		name := person
		if p := first(person, func(n *html.Node) bool { return n.DataAtom == atom.P && hasClassAttr("name")(n) }); p != nil {
			name = p
		}
		c.Name = textExcept(name, func(n *html.Node) bool { return hasClassAttr("job-tag")(n) || hasClassAttr("title")(n) })
	}
	if v := attr(table, "current-interview-stage-id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return c, &ParseError{What: fmt.Sprintf("person table current-interview-stage-id=%q is not numeric", v)}
		}
		c.InterviewStageID = &id
	}
	if p := first(person, func(n *html.Node) bool { return n.DataAtom == atom.P && hasClassAttr("title")(n) }); p != nil {
		c.Company = text(p)
	}
	if status := first(tr, hasClassAttr("status")); status != nil {
		c.Stage, c.StatusText = splitStatusCell(status)
	}
	if p := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.P && hasClassAttr("job")(n) }); p != nil {
		c.Job = text(p)
	}
	return c, nil
}

// personLinkIDs reads /people/<person>?application_id=<app>... .
func personLinkIDs(href string) (int64, int64, error) {
	u, err := url.Parse(href)
	if err != nil {
		return 0, 0, &ParseError{What: "candidate link is not a URL"}
	}
	rest, ok := strings.CutPrefix(u.Path, "/people/")
	if !ok {
		return 0, 0, &ParseError{What: "candidate link is not under /people/"}
	}
	pid, err := strconv.ParseInt(strings.Trim(rest, "/"), 10, 64)
	if err != nil {
		return 0, 0, &ParseError{What: "candidate link has a non-numeric person id"}
	}
	aid, err := strconv.ParseInt(u.Query().Get("application_id"), 10, 64)
	if err != nil {
		return 0, 0, &ParseError{What: "candidate link has a non-numeric application_id"}
	}
	return pid, aid, nil
}

// splitStatusCell reads div.status. Active rows render "<Stage> · <status
// text>" inside a.toggle-interviews. Rejected and hired rows have no anchor
// and lead with a span whose class starts with status- (status-rejected,
// status-hired): "<status text> · <Stage>". The separator may sit in its own
// span; text() joins text nodes without inserting spaces, so it still
// splits.
func splitStatusCell(status *html.Node) (stage, statusText string) {
	statusFirst := first(status, func(n *html.Node) bool {
		if n.DataAtom != atom.Span {
			return false
		}
		for _, class := range strings.Fields(attr(n, "class")) {
			if strings.HasPrefix(class, "status-") {
				return true
			}
		}
		return false
	}) != nil
	full := status
	if a := first(status, func(n *html.Node) bool { return n.DataAtom == atom.A }); a != nil {
		full = a
	}
	return splitStatusText(text(full), statusFirst)
}

// splitStatusText splits the collapsed status cell text. Without a
// separator, "Needs decision in <Stage>" is status text "Needs decision"
// and the named stage; any other separatorless text is the stage (active)
// or the status text (status-first), so a stage-only cell such as "Offer"
// stays as it is.
func splitStatusText(s string, statusFirst bool) (stage, statusText string) {
	before, after, found := strings.Cut(s, stageSeparator)
	switch {
	case found && statusFirst:
		return collapse(after), collapse(before)
	case found:
		return collapse(before), collapse(after)
	}
	if rest, ok := strings.CutPrefix(s, needsDecisionPrefix); ok && collapse(rest) != "" {
		return collapse(rest), needsDecisionStatus
	}
	if statusFirst {
		return "", collapse(s)
	}
	return collapse(s), ""
}

// textExcept is text(n) with the subtrees matching skip left out.
func textExcept(n *html.Node, skip func(*html.Node) bool) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && skip(c) {
				continue
			}
			walk(c)
		}
	}
	walk(n)
	return collapse(b.String())
}

// text is the collapsed text content of n and its descendants.
func text(n *html.Node) string {
	return textExcept(n, func(*html.Node) bool { return false })
}

// collapse trims and squeezes whitespace, including non-breaking spaces.
func collapse(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == ' ' }), " ")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClassAttr(class string) func(*html.Node) bool {
	return func(n *html.Node) bool { return n.Type == html.ElementNode && hasClass(attr(n, "class"), class) }
}

func findAll(root *html.Node, match func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n != root && n.Type == html.ElementNode && match(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func first(root *html.Node, match func(*html.Node) bool) *html.Node {
	if all := findAll(root, match); len(all) > 0 {
		return all[0]
	}
	return nil
}
