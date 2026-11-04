package greenhouse

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Tracking links: the "Get a Tracking Link" modal on the Job Posts page
// (read live 2026-11-04). GET /sourcing/tracking_links/new answers an HTML
// fragment holding form#create_tracking_link_form with a hidden
// greenhouse_job_application_id and select#tracking_link_source_id listing
// every tenant source by optgroup.

const (
	trackingLinkFormID   = "create_tracking_link_form"
	trackingLinkSelectID = "tracking_link_source_id"
	trackingLinkPostName = "greenhouse_job_application_id"
)

// TrackingLinkSource is one <option> of the modal's source select. Group
// is the enclosing optgroup label, empty for an option outside any group.
type TrackingLinkSource struct {
	ID    int64
	Name  string
	Group string
}

// ParseTrackingLinkModal parses the modal fragment for postID. The fragment
// is recognized by form#create_tracking_link_form whose hidden
// greenhouse_job_application_id equals postID; anything else is a
// ParseError (the 404 page, the hiring_plan_id variant with a post select,
// a form for another post). Options with an empty value (the placeholder)
// are skipped; a non-numeric value or a repeated id is a ParseError. A
// select holding only the placeholder is an empty result.
func ParseTrackingLinkModal(body []byte, postID int64) ([]TrackingLinkSource, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, &ParseError{What: "tracking link modal is not HTML: " + err.Error()}
	}
	form := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Form && attr(n, "id") == trackingLinkFormID })
	if form == nil {
		return nil, &ParseError{What: "no tracking link form (no form#" + trackingLinkFormID + ") in fragment"}
	}
	hidden := first(form, func(n *html.Node) bool { return n.DataAtom == atom.Input && attr(n, "name") == trackingLinkPostName })
	if hidden == nil {
		return nil, &ParseError{What: "tracking link form has no hidden input " + trackingLinkPostName}
	}
	if v := strings.TrimSpace(attr(hidden, "value")); v != strconv.FormatInt(postID, 10) {
		return nil, &ParseError{What: fmt.Sprintf("tracking link form is for job post %q, not %d", v, postID)}
	}
	sel := first(form, func(n *html.Node) bool { return n.DataAtom == atom.Select && attr(n, "id") == trackingLinkSelectID })
	if sel == nil {
		return nil, &ParseError{What: "tracking link form has no select#" + trackingLinkSelectID}
	}
	sources := []TrackingLinkSource{}
	seen := map[int64]bool{}
	for _, opt := range findAll(sel, func(n *html.Node) bool { return n.DataAtom == atom.Option }) {
		raw := strings.TrimSpace(attr(opt, "value"))
		if raw == "" {
			continue
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, &ParseError{What: fmt.Sprintf("tracking link source value %q is not numeric", raw)}
		}
		if seen[id] {
			return nil, &ParseError{What: fmt.Sprintf("tracking link source %d appears twice in the select", id)}
		}
		seen[id] = true
		sources = append(sources, TrackingLinkSource{ID: id, Name: text(opt), Group: optgroupLabel(opt, sel)})
	}
	return sources, nil
}

// optgroupLabel is the label of the nearest optgroup between opt and sel.
func optgroupLabel(opt, sel *html.Node) string {
	for p := opt.Parent; p != nil && p != sel; p = p.Parent {
		if p.DataAtom == atom.Optgroup {
			return collapse(attr(p, "label"))
		}
	}
	return ""
}

// TrackingLinkSourceRow is one tracking-link sources row.
type TrackingLinkSourceRow struct {
	Input     string `json:"input"`
	JobPostID int64  `json:"job_post_id"`
	SourceID  int64  `json:"source_id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
}

// NewTrackingLinkSourceRows maps the select's options to rows in page
// order.
func NewTrackingLinkSourceRows(input string, postID int64, sources []TrackingLinkSource) []TrackingLinkSourceRow {
	rows := make([]TrackingLinkSourceRow, 0, len(sources))
	for _, s := range sources {
		rows = append(rows, TrackingLinkSourceRow{Input: input, JobPostID: postID, SourceID: s.ID, Name: s.Name, Group: s.Group})
	}
	return rows
}

// TrackingLinkCreatePath is POST /sourcing/tracking_links, the modal's
// form action. Form-encoded; idempotent per (post, user_id, source_id),
// verified live 2026-11-04 with three identical posts.
const TrackingLinkCreatePath = "/sourcing/tracking_links"

// trackingLinkHost is the short-link host the server answers with.
const trackingLinkHost = "grnh.se"

// TrackingLinkForm is the create form: the post, the credited user (sent
// empty for nobody, never 0, because the empty form is the one verified
// idempotent), and the source.
func TrackingLinkForm(postID, sourceID int64, creditedUserID *int64) url.Values {
	form := url.Values{}
	form.Set(trackingLinkPostName, strconv.FormatInt(postID, 10))
	user := ""
	if creditedUserID != nil {
		user = strconv.FormatInt(*creditedUserID, 10)
	}
	form.Set("user_id", user)
	form.Set("source_id", strconv.FormatInt(sourceID, 10))
	return form
}

// TrackingLinkResponse is the create response:
// {"status":"success","url":"https://grnh.se/<token>"} on 200 and
// {"status":"error"} on 404.
type TrackingLinkResponse struct {
	Status string `json:"status"`
	URL    string `json:"url"`
}

// trackingLinkTokenPattern is the token charset: the live tokens are short
// lower-case alphanumerics; URL-safe base64 characters are tolerated.
var trackingLinkTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// TrackingLinkToken validates a short link and returns its token. The link
// must be https on grnh.se with exactly one non-empty path segment of
// URL-safe characters and no userinfo, query, or fragment; anything else
// is an error and the caller treats the write outcome as unknown. The
// rejected value is never repeated in the error: an unexpected URL from
// the server is exactly what must not reach output.
func TrackingLinkToken(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("the tracking link url does not parse")
	}
	switch {
	case u.Scheme != "https":
		return "", errors.New("the tracking link url is not https")
	case !strings.EqualFold(u.Host, trackingLinkHost):
		return "", errors.New("the tracking link url is not on " + trackingLinkHost)
	case u.User != nil:
		return "", errors.New("the tracking link url carries userinfo")
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "":
		return "", errors.New("the tracking link url carries a query or fragment")
	}
	token, ok := strings.CutPrefix(u.Path, "/")
	if !ok || token == "" || strings.Contains(token, "/") || !trackingLinkTokenPattern.MatchString(token) || u.EscapedPath() != u.Path {
		return "", fmt.Errorf("the tracking link url is not https://%s/<token>", trackingLinkHost)
	}
	return token, nil
}

// TrackingLinkRow is the one row tracking-link create prints. URL is the
// server's short link verbatim after validation: the one url a row may
// copy from a response (SPEC.md "Privacy").
type TrackingLinkRow struct {
	Input          string `json:"input"`
	JobPostID      int64  `json:"job_post_id"`
	SourceID       int64  `json:"source_id"`
	Source         string `json:"source"`
	CreditedUserID *int64 `json:"credited_user_id"`
	Token          string `json:"token"`
	URL            string `json:"url"`
}
