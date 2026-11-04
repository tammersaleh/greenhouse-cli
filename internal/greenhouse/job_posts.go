package greenhouse

import (
	"bytes"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Job posts: the Job Setup > Job Posts page, /plans/<job>/jobapp
// (server-rendered table#job_applications, read live 2026-11-04). It is
// the only place that exposes job post ids, which tracking links are
// addressed by.

// JobPostsPath is the Job Posts page of one job.
func JobPostsPath(jobID int64) string {
	return fmt.Sprintf("/plans/%d/jobapp", jobID)
}

// JobPost is one tr.job-application. FirstPublished is the cell text as
// shown (MM/DD/YYYY), empty when the cell is blank. JobBoardID and JobBoard
// are nil when the board cell has no link.
type JobPost struct {
	ID                     int64
	Title                  string
	Internal               bool
	Live                   bool
	Primary                bool
	TrackingLinksSupported bool
	Location               string
	FirstPublished         string
	JobBoardID             *int64
	JobBoard               *string
}

// jobPostsTableID recognizes the page.
const jobPostsTableID = "job_applications"

// ParseJobPosts parses /plans/<job>/jobapp. The page is recognized by
// table#job_applications; without it the body is a ParseError, never an
// empty result. One JobPost per tr.job-application inside the table. A row
// that is neither internal nor external or both, that lacks its
// primary_post radio or its title, a non-numeric post or board id, a
// repeated post id, or a tracking-link modal path naming another post is
// a ParseError.
func ParseJobPosts(body []byte) ([]JobPost, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, &ParseError{What: "job posts page is not HTML: " + err.Error()}
	}
	table := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Table && attr(n, "id") == jobPostsTableID })
	if table == nil {
		return nil, &ParseError{What: "no job posts table (no table#" + jobPostsTableID + ") in page"}
	}
	posts := []JobPost{}
	seen := map[int64]bool{}
	for _, tr := range findAll(table, func(n *html.Node) bool { return n.DataAtom == atom.Tr && hasClassAttr("job-application")(n) }) {
		p, err := parseJobPostRow(tr)
		if err != nil {
			return nil, err
		}
		if seen[p.ID] {
			return nil, &ParseError{What: fmt.Sprintf("job post %d appears twice in the table", p.ID)}
		}
		seen[p.ID] = true
		posts = append(posts, p)
	}
	return posts, nil
}

func parseJobPostRow(tr *html.Node) (JobPost, error) {
	var p JobPost
	classes := attr(tr, "class")
	internal, external := hasClass(classes, "internal"), hasClass(classes, "external")
	switch {
	case internal && external:
		return p, &ParseError{What: "job post row is both internal and external"}
	case !internal && !external:
		return p, &ParseError{What: "job post row is neither internal nor external"}
	}
	p.Internal = internal
	p.Live = hasClass(classes, "live")

	radio := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.Input && attr(n, "name") == "primary_post" })
	if radio == nil {
		return p, &ParseError{What: "job post row without an input[name=primary_post]"}
	}
	id, err := strconv.ParseInt(strings.TrimSpace(attr(radio, "value")), 10, 64)
	if err != nil {
		return p, &ParseError{What: fmt.Sprintf("job post id %q is not numeric", attr(radio, "value"))}
	}
	p.ID = id
	p.Primary = hasAttr(radio, "checked")

	title := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.Span && hasClassAttr("job-application-title")(n) })
	if title == nil {
		return p, &ParseError{What: fmt.Sprintf("job post %d has no span.job-application-title", id)}
	}
	p.Title = textExcept(title, hasClassAttr("job-tag"))

	if offices := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.Span && hasClassAttr("job-application__offices")(n) }); offices != nil {
		p.Location = stripParens(text(offices))
	}
	if cell := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.Td && hasClassAttr("first-published-column")(n) }); cell != nil {
		p.FirstPublished = text(cell)
	}
	if board := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.Td && hasClassAttr("board-column")(n) }); board != nil {
		if a := first(board, func(n *html.Node) bool { return n.DataAtom == atom.A && attr(n, "href") != "" }); a != nil {
			boardID, err := jobBoardID(attr(a, "href"))
			if err != nil {
				return p, err
			}
			name := text(a)
			p.JobBoardID, p.JobBoard = &boardID, &name
		}
	}
	if icon := first(tr, func(n *html.Node) bool { return n.DataAtom == atom.A && hasClassAttr("js-tracking-link-icon")(n) }); icon != nil {
		modal := attr(icon, "modal_path")
		if want := TrackingLinkModalPath(id); modal != want {
			return p, &ParseError{What: fmt.Sprintf("job post %d tracking-link modal path is %q, want %q", id, modal, want)}
		}
		p.TrackingLinksSupported = true
	}
	return p, nil
}

// jobBoardID reads /jobboard/<id> from a board-column link.
func jobBoardID(href string) (int64, error) {
	u, err := url.Parse(href)
	if err != nil {
		return 0, &ParseError{What: "job board link is not a URL"}
	}
	rest, ok := strings.CutPrefix(u.Path, "/jobboard/")
	if !ok {
		return 0, &ParseError{What: fmt.Sprintf("job board link %q is not under /jobboard/", u.Path)}
	}
	id, err := strconv.ParseInt(strings.Trim(rest, "/"), 10, 64)
	if err != nil {
		return 0, &ParseError{What: fmt.Sprintf("job board id %q is not numeric", strings.Trim(rest, "/"))}
	}
	return id, nil
}

// stripParens drops one pair of surrounding parentheses, as the offices
// span renders "(City, ST / City, ST)".
func stripParens(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

// publishedLayout is how the Job Posts page renders first-published dates.
const publishedLayout = "01/02/2006"

// JobPostRow is one job posts row.
type JobPostRow struct {
	Input                  string  `json:"input"`
	JobID                  int64   `json:"job_id"`
	JobPostID              int64   `json:"job_post_id"`
	Title                  string  `json:"title"`
	Internal               bool    `json:"internal"`
	Live                   bool    `json:"live"`
	Primary                bool    `json:"primary"`
	TrackingLinksSupported bool    `json:"tracking_links_supported"`
	Location               string  `json:"location"`
	FirstPublishedAt       *string `json:"first_published_at"`
	FirstPublishedAtISO    string  `json:"first_published_at_iso,omitempty"`
	JobBoardID             *int64  `json:"job_board_id"`
	JobBoard               *string `json:"job_board"`
	URL                    string  `json:"url"`
}

// NewJobPostRows maps the page's posts to rows in page order. The
// first-published text is kept as shown with an _iso sibling when it
// parses as MM/DD/YYYY; a blank cell is null.
func NewJobPostRows(input string, jobID int64, posts []JobPost, pages PageURL) []JobPostRow {
	rows := make([]JobPostRow, 0, len(posts))
	for _, p := range posts {
		row := JobPostRow{
			Input: input, JobID: jobID, JobPostID: p.ID, Title: p.Title, Internal: p.Internal, Live: p.Live,
			Primary: p.Primary, TrackingLinksSupported: p.TrackingLinksSupported, Location: p.Location,
			JobBoardID: p.JobBoardID, JobBoard: p.JobBoard, URL: pages.JobPosts(jobID),
		}
		if p.FirstPublished != "" {
			published := p.FirstPublished
			row.FirstPublishedAt = &published
			if t, err := time.Parse(publishedLayout, published); err == nil {
				row.FirstPublishedAtISO = t.Format("2006-01-02")
			}
		}
		rows = append(rows, row)
	}
	return rows
}
