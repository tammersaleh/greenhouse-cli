package greenhouse

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestValidateDocuments(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string // substring of the ParseError; "" means valid
	}{
		{"empty array", `[]`, ""},
		{"full element", `[{"id":1,"type":"resume","extension":"pdf","display_name":"Resume","file_name":"r.pdf","downloadUrl":"https://files.example.com/a?X-Amz-Signature=FAKESIG123","virus_status":"no_virus_detected","visibility":"publicly_visible","stage_name":null,"fromMyGreenhouseProfile":false,"set_tht":false,"pdf_preview":null,"adobeAgreementId":null}]`, ""},
		{"no downloadUrl is still a valid listing", `[{"id":1,"type":"other"}]`, ""},
		{"null body", `null`, "null"},
		{"missing id", `[{"type":"resume"}]`, "documents[0] lacks a positive integer id"},
		{"zero id", `[{"id":0,"type":"resume"}]`, "documents[0] lacks a positive integer id"},
		{"negative id", `[{"id":-5,"type":"resume"}]`, "positive integer id"},
		{"missing type", `[{"id":1,"type":"resume"},{"id":2}]`, "documents[1] (id 2) lacks a string type"},
		{"null type", `[{"id":1,"type":null}]`, "lacks a string type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var docs *[]Document
			if err := json.Unmarshal([]byte(tt.body), &docs); err != nil {
				t.Fatal(err)
			}
			err := ValidateDocuments(docs)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("got %v, want ParseError", err)
			}
			if !strings.Contains(pe.What, tt.wantErr) {
				t.Fatalf("got %q, want substring %q", pe.What, tt.wantErr)
			}
		})
	}
}

func TestValidateDocumentsRejectsNonInteger(t *testing.T) {
	// A fractional or string id fails at decode time, before validation.
	for _, body := range []string{`[{"id":1.5,"type":"resume"}]`, `[{"id":"1","type":"resume"}]`, `{"id":1}`} {
		var docs *[]Document
		if err := json.Unmarshal([]byte(body), &docs); err == nil {
			t.Errorf("%s decoded without error", body)
		}
	}
}

func str(s string) *string { return &s }

func TestFilterDocuments(t *testing.T) {
	docs := []Document{{ID: 1, Type: str("resume")}, {ID: 2, Type: str("cover_letter")}, {ID: 3, Type: str("resume")}, {ID: 4, Type: str("other")}}
	tests := []struct {
		typ  string
		want []int64
	}{
		{"", []int64{1, 2, 3, 4}},
		{"resume", []int64{1, 3}},
		{"cover_letter", []int64{2}},
		{"other", []int64{4}},
		{"transcript", []int64{}},
	}
	for _, tt := range tests {
		t.Run("type="+tt.typ, func(t *testing.T) {
			got := FilterDocuments(docs, tt.typ)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d documents, want %d", len(got), len(tt.want))
			}
			for i, d := range got {
				if d.ID != tt.want[i] {
					t.Errorf("[%d] id %d want %d", i, d.ID, tt.want[i])
				}
			}
		})
	}
}

func TestDocumentFileName(t *testing.T) {
	tests := []struct {
		name string
		typ  *string
		ext  string
		want string
	}{
		{"plain", str("resume"), "pdf", "2001-resume-7.pdf"},
		{"underscore kept in type", str("cover_letter"), "docx", "2001-cover_letter-7.docx"},
		{"upper-cased server strings", str("Resume"), "PDF", "2001-resume-7.pdf"},
		{"path traversal in type", str("../../escape"), "pdf", "2001-escape-7.pdf"},
		{"slashes and dots in extension", str("other"), "../sh", "2001-other-7.sh"},
		{"spaces and punctuation", str("cover letter!"), "p d f", "2001-coverletter-7.pdf"},
		{"underscore not allowed in extension", str("other"), "tar_gz", "2001-other-7.targz"},
		{"empty type", str(""), "txt", "2001-other-7.txt"},
		{"nil type", nil, "txt", "2001-other-7.txt"},
		{"empty extension", str("resume"), "", "2001-resume-7.bin"},
		{"only unsafe characters", str("../"), "..", "2001-other-7.bin"},
		{"unicode dropped", str("résumé"), "pdf", "2001-rsum-7.pdf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DocumentFileName(2001, Document{ID: 7, Type: tt.typ, Extension: tt.ext, FileName: "../../ignored.pdf"})
			if got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
			if strings.ContainsAny(got, "/\\") || strings.Contains(got, "..") {
				t.Fatalf("%q is not a safe path component", got)
			}
		})
	}
}

func TestNewDocumentRowOmitsURLs(t *testing.T) {
	stage := "Onsite"
	d := Document{
		ID: 7, Type: str("resume"), Extension: "pdf", DisplayName: "Resume", FileName: "alice-resume.pdf",
		Visibility: "publicly_visible", VirusStatus: DocumentVirusClean, StageName: &stage, FromProfile: true,
		DownloadURL: "https://files.example.com/a?X-Amz-Signature=FAKESIG123",
	}
	b, err := json.Marshal(NewDocumentRow("7", 2001, d))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, bad := range []string{"FAKESIG123", "files.example.com", "Url", "_url", "path", "bytes"} {
		if strings.Contains(s, bad) {
			t.Errorf("row carries %q: %s", bad, s)
		}
	}
	for _, want := range []string{`"input":"7"`, `"application_id":2001`, `"document_id":7`, `"type":"resume"`, `"extension":"pdf"`,
		`"display_name":"Resume"`, `"file_name":"alice-resume.pdf"`, `"visibility":"publicly_visible"`,
		`"virus_status":"no_virus_detected"`, `"stage_name":"Onsite"`, `"from_profile":true`} {
		if !strings.Contains(s, want) {
			t.Errorf("row lacks %s: %s", want, s)
		}
	}
	// A downloaded row carries path and bytes, even for an empty file.
	row := NewDocumentRow("7", 2001, d)
	var zero int64
	row.Path, row.Bytes = "/tmp/out/2001-resume-7.pdf", &zero
	b, _ = json.Marshal(row)
	if !strings.Contains(string(b), `"path":"/tmp/out/2001-resume-7.pdf"`) || !strings.Contains(string(b), `"bytes":0`) {
		t.Fatalf("downloaded row lacks path or bytes: %s", b)
	}
	// A null stage_name stays null rather than disappearing.
	d.StageName = nil
	b, _ = json.Marshal(NewDocumentRow("7", 2001, d))
	if !strings.Contains(string(b), `"stage_name":null`) {
		t.Fatalf("null stage_name dropped: %s", b)
	}
}
