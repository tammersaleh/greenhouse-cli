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
type Candidate struct {
	PersonID            int64
	ApplicationID       int64
	Name                string
	Company             string
	Stage               string
	StatusText          string
	Job                 string
	InterviewKitPending bool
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

// stageSeparator splits the status anchor "<Stage> · <status text>".
const stageSeparator = "·"

// ParseCandidateTable parses /plans/<job>/candidates and /people pages.
// The table is recognized by a cell carrying class person-info-column
// (header or body); a page without one is a ParseError, a table with no
// candidate rows is an empty result. Every td.person-info-column must sit
// in a tr.candidate row and every candidate row must carry one, so a
// renamed row class is a ParseError rather than an empty result. A
// candidate row whose person link lacks numeric person and application ids
// is a ParseError.
func ParseCandidateTable(body []byte) (*CandidateTable, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, &ParseError{What: "candidate page is not HTML: " + err.Error()}
	}
	var table *html.Node
	for _, t := range findAll(doc, func(n *html.Node) bool { return n.DataAtom == atom.Table }) {
		if len(findAll(t, hasClassAttr("person-info-column"))) > 0 {
			table = t
			break
		}
	}
	if table == nil {
		return nil, &ParseError{What: "no candidate table (no person-info-column cell) in page"}
	}
	out := &CandidateTable{Rows: []Candidate{}}
	rows := findAll(table, func(n *html.Node) bool { return n.DataAtom == atom.Tr && hasClassAttr("candidate")(n) })
	cells := findAll(table, func(n *html.Node) bool { return n.DataAtom == atom.Td && hasClassAttr("person-info-column")(n) })
	if len(cells) != len(rows) {
		return nil, &ParseError{What: fmt.Sprintf("candidate table has %d person cells but %d candidate rows", len(cells), len(rows))}
	}
	for _, tr := range rows {
		c, err := parseCandidateRow(tr)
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

func parseCandidateRow(tr *html.Node) (Candidate, error) {
	var c Candidate
	person := first(tr, hasClassAttr("person-info-column"))
	if person == nil {
		return c, &ParseError{What: "candidate row without a person-info-column cell"}
	}
	link := first(person, func(n *html.Node) bool { return n.DataAtom == atom.A && attr(n, "href") != "" })
	if link == nil {
		return c, &ParseError{What: "candidate row without a person link"}
	}
	pid, aid, err := personLinkIDs(attr(link, "href"))
	if err != nil {
		return c, err
	}
	c.PersonID, c.ApplicationID = pid, aid
	c.Name = text(link)
	if p := first(person, func(n *html.Node) bool { return n.DataAtom == atom.P && hasClassAttr("title")(n) }); p != nil {
		c.Company = text(p)
	}
	if status := first(tr, hasClassAttr("status")); status != nil {
		full := status
		if a := first(status, func(n *html.Node) bool { return n.DataAtom == atom.A }); a != nil {
			full = a
		}
		c.Stage, c.StatusText = splitStage(text(full))
	}
	if p := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.P && hasClassAttr("job")(n) }); p != nil {
		c.Job = text(p)
	}
	c.InterviewKitPending = first(tr, func(n *html.Node) bool { return n.DataAtom == atom.A && hasClassAttr("submit-feedback-link")(n) }) != nil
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

// splitStage separates "<Stage> · <status text>". Without the separator
// the whole text is the stage.
func splitStage(s string) (string, string) {
	stage, status, _ := strings.Cut(s, stageSeparator)
	return collapse(stage), collapse(status)
}

// text is the collapsed text content of n and its descendants.
func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return collapse(b.String())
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
