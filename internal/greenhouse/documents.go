package greenhouse

import (
	"fmt"
	"strings"
)

// DocumentVirusClean is the virus_status Greenhouse gives a file it has
// scanned and cleared. Anything else is never downloaded.
const DocumentVirusClean = "no_virus_detected"

// DocumentTypes are the --type values; the server strings seen live.
var DocumentTypes = []string{"resume", "cover_letter", "other"}

// DocumentsPath lists the files attached to one application. Keyed by
// application id, not person id.
func DocumentsPath(appID int64) string {
	return fmt.Sprintf("/candidate_profiles/%d/documents", appID)
}

// Document is one element of GET /candidate_profiles/<app>/documents, as
// served on 2026-10-14. DownloadURL is consumed inside the CLI and never
// emitted; previewUrl, pdf_preview, set_tht, and adobeAgreementId are not
// decoded. Type is a pointer so a missing key is a ParseError.
type Document struct {
	ID          int64   `json:"id"`
	Type        *string `json:"type"`
	Extension   string  `json:"extension"`
	DisplayName string  `json:"display_name"`
	FileName    string  `json:"file_name"`
	Visibility  string  `json:"visibility"`
	VirusStatus string  `json:"virus_status"`
	StageName   *string `json:"stage_name"`
	FromProfile bool    `json:"fromMyGreenhouseProfile"`
	DownloadURL string  `json:"downloadUrl"`
}

// ValidateDocuments checks the decoded listing: nil (a null body) is a
// ParseError, as is an element without a positive integer id or a string
// type. An empty list is valid.
func ValidateDocuments(docs *[]Document) error {
	if docs == nil {
		return &ParseError{What: "documents body is null, not an array"}
	}
	for i, d := range *docs {
		if d.ID <= 0 {
			return &ParseError{What: fmt.Sprintf("documents[%d] lacks a positive integer id", i)}
		}
		if d.Type == nil {
			return &ParseError{What: fmt.Sprintf("documents[%d] (id %d) lacks a string type", i, d.ID)}
		}
	}
	return nil
}

// FilterDocuments keeps the documents whose type equals typ, in server
// order. An empty typ keeps everything.
func FilterDocuments(docs []Document, typ string) []Document {
	if typ == "" {
		return docs
	}
	out := make([]Document, 0, len(docs))
	for _, d := range docs {
		if d.Type != nil && *d.Type == typ {
			out = append(out, d)
		}
	}
	return out
}

// DocumentFileName is <app>-<type>-<id>.<ext>: deterministic across reruns
// and safe as a path component. type and extension are server strings, so
// both are lower-cased and reduced to their allowed alphabets, with other
// and bin standing in for an empty result. file_name, which the candidate
// chose, is never used.
func DocumentFileName(appID int64, d Document) string {
	typ := ""
	if d.Type != nil {
		typ = *d.Type
	}
	return fmt.Sprintf("%d-%s-%d.%s", appID,
		sanitizeToken(typ, true, "other"), d.ID, sanitizeToken(d.Extension, false, "bin"))
}

// sanitizeToken lower-cases s and drops every rune outside [a-z0-9], plus
// '_' when underscore is set. def replaces an empty result.
func sanitizeToken(s string, underscore bool, def string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '_' && underscore:
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return def
	}
	return b.String()
}

// DocumentRow is one application documents row. Path and Bytes are set
// only when the file was written.
type DocumentRow struct {
	Input         string  `json:"input"`
	ApplicationID int64   `json:"application_id"`
	DocumentID    int64   `json:"document_id"`
	Type          string  `json:"type"`
	Extension     string  `json:"extension"`
	DisplayName   string  `json:"display_name"`
	FileName      string  `json:"file_name"`
	Visibility    string  `json:"visibility"`
	VirusStatus   string  `json:"virus_status"`
	StageName     *string `json:"stage_name"`
	FromProfile   bool    `json:"from_profile"`
	Path          string  `json:"path,omitempty"`
	Bytes         *int64  `json:"bytes,omitempty"`
}

// NewDocumentRow maps one validated document to its row.
func NewDocumentRow(input string, appID int64, d Document) DocumentRow {
	typ := ""
	if d.Type != nil {
		typ = *d.Type
	}
	return DocumentRow{
		Input: input, ApplicationID: appID, DocumentID: d.ID, Type: typ, Extension: d.Extension,
		DisplayName: d.DisplayName, FileName: d.FileName, Visibility: d.Visibility,
		VirusStatus: d.VirusStatus, StageName: d.StageName, FromProfile: d.FromProfile,
	}
}
