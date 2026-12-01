package greenhouse

import (
	"strconv"
	"strings"
)

// PageURL builds the url and scorecard_url fields: browser links to the
// Greenhouse page for a row, from the configured host (--api-url) and
// numeric ids. It is the single place that builds one; neither is ever
// copied from a server response (SPEC.md "Privacy").
type PageURL struct {
	base string
}

// NewPageURL takes the resolved --api-url. Trailing slashes are dropped so
// the link never carries "//".
func NewPageURL(base string) PageURL {
	return PageURL{base: strings.TrimRight(base, "/")}
}

// Job links to the job dashboard, /sdash/<job>.
func (p PageURL) Job(jobID int64) string {
	return p.base + "/sdash/" + strconv.FormatInt(jobID, 10)
}

// Application links to the candidate profile for one application,
// /people/<person>?application_id=<app>, the form Greenhouse's own
// candidate-table links use (personLinkIDs parses the inverse).
func (p PageURL) Application(personID, appID int64) string {
	return p.base + "/people/" + strconv.FormatInt(personID, 10) + "?application_id=" + strconv.FormatInt(appID, 10)
}

// Person links to the candidate profile without an application,
// /people/<person>; Greenhouse opens the person's latest application.
func (p PageURL) Person(personID int64) string {
	return p.base + "/people/" + strconv.FormatInt(personID, 10)
}

// JobPosts links to the job's Job Setup > Job Posts page,
// /plans/<job>/jobapp, the page job posts reads.
func (p PageURL) JobPosts(jobID int64) string {
	return p.base + "/plans/" + strconv.FormatInt(jobID, 10) + "/jobapp"
}

// Scorecard links to the scorecard form of one interview,
// /guides/<kit>/people/<person>?application_id=<app>#scorecard. The guide
// id in the path is the interview's interview_kit_id. The page shows the
// form to whichever logged-in interviewer opens it.
func (p PageURL) Scorecard(kitID, personID, appID int64) string {
	return p.base + "/guides/" + strconv.FormatInt(kitID, 10) + "/people/" + strconv.FormatInt(personID, 10) +
		"?application_id=" + strconv.FormatInt(appID, 10) + "#scorecard"
}
