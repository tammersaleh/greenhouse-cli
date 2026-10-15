package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// presignedQuery stands in for what S3 puts on a presigned URL: the
// signature and the candidate's file name. Neither may ever be printed.
const presignedQuery = "?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Signature=FAKESIG123&response-content-disposition=attachment%3B%20filename%3D%22secret-name.pdf%22"

// docFixture is one synthetic element of GET /candidate_profiles/<app>/documents.
type docFixture struct {
	id          int64
	typ         string
	ext         string
	virus       string
	downloadURL string // "" omits the key
	stage       *string
	display     string // "" means "Document <id>"
}

func (d docFixture) json() string {
	display := d.display
	if display == "" {
		display = fmt.Sprintf("Document %d", d.id)
	}
	m := map[string]any{
		"id": d.id, "type": d.typ, "extension": d.ext, "display_name": display,
		"file_name": d.typ + "." + d.ext, "virus_status": d.virus, "visibility": "publicly_visible",
		"previewUrl": fmt.Sprintf("/attachment_previews/%d?width=800", d.id), "set_tht": false, "pdf_preview": nil,
		"adobeAgreementId": nil, "stage_name": d.stage, "fromMyGreenhouseProfile": d.typ == "resume",
	}
	if d.downloadURL != "" {
		m["downloadUrl"] = d.downloadURL
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func docsJSON(docs ...docFixture) string {
	parts := make([]string, len(docs))
	for i, d := range docs {
		parts[i] = d.json()
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// serveDocuments installs the listing for app, demanding the live session
// and the XHR header like the other JSON endpoints.
func serveDocuments(f *fakeGreenhouse, app int64, body string) {
	f.handle(fmt.Sprintf("/candidate_profiles/%d/documents", app), func(w http.ResponseWriter, r *http.Request) {
		if sessionOf(r) != "live-session" {
			http.Redirect(w, r, "/users/sign_in.json", http.StatusFound)
			return
		}
		if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	})
}

// servePresigned installs a file at /files/<name> on the fake; the URL it
// returns carries the presigned query.
func servePresigned(f *fakeGreenhouse, name string, h http.HandlerFunc) string {
	f.handle("/files/"+name, h)
	return f.srv.URL + "/files/" + name + presignedQuery
}

func fileBody(content string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.WriteString(w, content)
	}
}

func loggedInTLS(t *testing.T) *fakeGreenhouse {
	t.Helper()
	f := newFakeGreenhouseTLS(t)
	loggedIn(t, f, isolate(t), "live-session")
	return f
}

// assertNoPresignedLeak fails when stdout rows or stderr carry the
// signature or the disposition file name.
func assertNoPresignedLeak(t *testing.T, rows []map[string]any, stderr string) {
	t.Helper()
	for _, row := range rows {
		b, _ := json.Marshal(row)
		for _, bad := range []string{"FAKESIG123", "secret-name", "X-Amz", "/files/", "Url", "_url", "previewUrl", "attachment_previews", "set_tht", "adobe"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("stdout leaks %q: %s", bad, b)
			}
		}
	}
	for _, bad := range []string{"FAKESIG123", "secret-name", "X-Amz", "response-content"} {
		if strings.Contains(stderr, bad) {
			t.Errorf("stderr leaks %q: %s", bad, stderr)
		}
	}
}

// entries lists dir's names, so a leftover temp file shows up.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func TestApplicationDocumentsListsWithoutDownloading(t *testing.T) {
	f := loggedInTLS(t)
	stage := "Onsite"
	serveDocuments(f, 2001, docsJSON(
		docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: f.srv.URL + "/files/a" + presignedQuery, display: "Resume"},
		docFixture{id: 12, typ: "cover_letter", ext: "docx", virus: "no_virus_detected", downloadURL: f.srv.URL + "/files/b" + presignedQuery, stage: &stage, display: "Cover Letter"},
		docFixture{id: 13, typ: "other", ext: "txt", virus: "pending"}, // no downloadUrl at all
	))
	rows, stderr, err := run(t, f, "", "--trace", "application", "documents", "2001")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	assertNoPresignedLeak(t, rows, stderr)
	if len(rows) != 4 {
		t.Fatalf("got %d lines, want 3 rows and a trailer: %v", len(rows), rows)
	}
	want := []map[string]any{
		{"input": "2001", "application_id": 2001.0, "document_id": 11.0, "type": "resume", "extension": "pdf", "display_name": "Resume", "file_name": "resume.pdf",
			"visibility": "publicly_visible", "virus_status": "no_virus_detected", "stage_name": nil, "from_profile": true},
		{"input": "2001", "application_id": 2001.0, "document_id": 12.0, "type": "cover_letter", "extension": "docx", "display_name": "Cover Letter", "file_name": "cover_letter.docx",
			"visibility": "publicly_visible", "virus_status": "no_virus_detected", "stage_name": "Onsite", "from_profile": false},
		{"input": "2001", "application_id": 2001.0, "document_id": 13.0, "type": "other", "extension": "txt", "display_name": "Document 13", "file_name": "other.txt",
			"visibility": "publicly_visible", "virus_status": "pending", "stage_name": nil, "from_profile": false},
	}
	for i, w := range want {
		if len(rows[i]) != len(w) {
			t.Errorf("row %d has keys %v, want %v", i, rows[i], w)
		}
		for k, v := range w {
			if rows[i][k] != v {
				t.Errorf("row %d %s = %v, want %v", i, k, rows[i][k], v)
			}
		}
		if _, ok := rows[i]["path"]; ok {
			t.Errorf("row %d carries path without --out", i)
		}
	}
	m := meta(t, rows)
	if m["has_more"] != false || m["error_count"] != nil {
		t.Fatalf("trailer %v", m)
	}
	// Exactly one request: the listing, with the cookie and XHR headers.
	reqs := f.seen()
	if len(reqs) != 1 || reqs[0].Path != "/candidate_profiles/2001/documents" {
		t.Fatalf("requests %+v", reqs)
	}
	if !strings.Contains(reqs[0].Cookie, "_session_id=live-session") || reqs[0].XHR != "XMLHttpRequest" {
		t.Fatalf("listing request lacked the session or XHR header: %+v", reqs[0])
	}
}

func TestApplicationDocumentsDownloadsIntoOut(t *testing.T) {
	f := loggedInTLS(t)
	resumeURL := servePresigned(f, "resume", fileBody("%PDF-1.4 synthetic"))
	letterURL := servePresigned(f, "letter", fileBody(""))
	serveDocuments(f, 2001, docsJSON(
		docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: resumeURL},
		docFixture{id: 12, typ: "Cover Letter", ext: "DOCX", virus: "no_virus_detected", downloadURL: letterURL},
	))
	dir := filepath.Join(t.TempDir(), "nested", "out") // does not exist yet
	rows, stderr, err := run(t, f, "", "--trace", "application", "documents", "2001", "--out", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	assertNoPresignedLeak(t, rows, stderr)
	if len(rows) != 3 {
		t.Fatalf("got %d lines: %v", len(rows), rows)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("out dir: %v %v", info, err)
	}
	wantFiles := []struct {
		name    string
		content string
		bytes   float64
	}{{"2001-resume-11.pdf", "%PDF-1.4 synthetic", 18}, {"2001-coverletter-12.docx", "", 0}}
	for i, w := range wantFiles {
		path := filepath.Join(dir, w.name)
		if rows[i]["path"] != path {
			t.Errorf("row %d path %v, want %s", i, rows[i]["path"], path)
		}
		if rows[i]["bytes"] != w.bytes {
			t.Errorf("row %d bytes %v, want %v", i, rows[i]["bytes"], w.bytes)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != w.content {
			t.Errorf("%s: %q %v", w.name, got, err)
		}
	}
	// The row keeps the server's original type and extension.
	if rows[1]["type"] != "Cover Letter" || rows[1]["extension"] != "DOCX" {
		t.Errorf("row 1 lost the server strings: %v", rows[1])
	}
	if got := entries(t, dir); len(got) != 2 {
		t.Fatalf("out dir holds %v, want exactly the two files", got)
	}
	if m := meta(t, rows); m["error_count"] != nil || m["has_more"] != false {
		t.Fatalf("trailer %v", m)
	}
	// The presigned requests carried no session cookie, even though the
	// host is the Greenhouse host, and the trace shows host and path only.
	presigned := 0
	for _, r := range f.seen() {
		if !strings.HasPrefix(r.Path, "/files/") {
			continue
		}
		presigned++
		if r.Cookie != "" {
			t.Errorf("presigned request %s carried Cookie %q", r.Path, r.Cookie)
		}
		if r.XHR != "" {
			t.Errorf("presigned request %s carried X-Requested-With", r.Path)
		}
		if r.Query.Get("X-Amz-Signature") != "FAKESIG123" {
			t.Errorf("presigned request %s lost its query: %v", r.Path, r.Query)
		}
	}
	if presigned != 2 {
		t.Fatalf("%d presigned requests, want 2", presigned)
	}
	if !strings.Contains(stderr, `"kind":"download"`) || !strings.Contains(stderr, `"path":"/files/resume"`) {
		t.Fatalf("trace lacks the download events: %s", stderr)
	}
}

func TestApplicationDocumentsOverwritesOnRerun(t *testing.T) {
	f := loggedInTLS(t)
	var version atomic.Int32
	u := servePresigned(f, "resume", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "v%d", version.Add(1))
	})
	serveDocuments(f, 2001, docsJSON(docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: u}))
	dir := t.TempDir()
	for _, want := range []string{"v1", "v2"} {
		if _, stderr, err := run(t, f, "", "application", "documents", "2001", "--out", dir); err != nil {
			t.Fatalf("%v\n%s", err, stderr)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "2001-resume-11.pdf"))
		if string(got) != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	if got := entries(t, dir); len(got) != 1 {
		t.Fatalf("out dir holds %v", got)
	}
}

func TestApplicationDocumentsTypeFilterSkipsOtherDownloads(t *testing.T) {
	f := loggedInTLS(t)
	resumeURL := servePresigned(f, "resume", fileBody("r"))
	letterURL := servePresigned(f, "letter", fileBody("l"))
	serveDocuments(f, 2001, docsJSON(
		docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: resumeURL},
		docFixture{id: 12, typ: "cover_letter", ext: "pdf", virus: "no_virus_detected", downloadURL: letterURL},
		docFixture{id: 13, typ: "other", ext: "txt", virus: "infected", downloadURL: "not a url"}, // filtered out: never validated
	))
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "application", "documents", "2001", "--type", "cover_letter", "--out", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if len(rows) != 2 || rows[0]["document_id"] != 12.0 {
		t.Fatalf("rows %v", rows)
	}
	if f.count("/files/resume") != 0 || f.count("/files/letter") != 1 {
		t.Fatalf("requests %+v", f.seen())
	}
	if got := entries(t, dir); len(got) != 1 || got[0] != "2001-cover_letter-12.pdf" {
		t.Fatalf("out dir holds %v", got)
	}
	if m := meta(t, rows); m["error_count"] != nil {
		t.Fatalf("trailer %v", m)
	}
}

func TestApplicationDocumentsFieldsProjectsOnly(t *testing.T) {
	f := loggedInTLS(t)
	u := servePresigned(f, "resume", fileBody("r"))
	serveDocuments(f, 2001, docsJSON(docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: u}))
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "--fields", "document_id", "application", "documents", "2001", "--out", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	// input always survives a projection.
	if len(rows[0]) != 2 || rows[0]["document_id"] != 11.0 || rows[0]["input"] != "2001" {
		t.Fatalf("row %v", rows[0])
	}
	if got := entries(t, dir); len(got) != 1 {
		t.Fatalf("--fields changed what was downloaded: %v", got)
	}
}

func TestApplicationDocumentsEscapingTypeStaysInsideOut(t *testing.T) {
	f := loggedInTLS(t)
	u := servePresigned(f, "evil", fileBody("x"))
	serveDocuments(f, 2001, docsJSON(docFixture{id: 11, typ: "../../escape", ext: "../sh", virus: "no_virus_detected", downloadURL: u}))
	root := t.TempDir()
	dir := filepath.Join(root, "a", "b")
	rows, stderr, err := run(t, f, "", "application", "documents", "2001", "--out", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	want := filepath.Join(dir, "2001-escape-11.sh")
	if rows[0]["path"] != want {
		t.Fatalf("path %v, want %s", rows[0]["path"], want)
	}
	var outside []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() && p != want {
			outside = append(outside, p)
		}
		return nil
	})
	if len(outside) != 0 {
		t.Fatalf("files written outside the target: %v", outside)
	}
}

func TestApplicationDocumentsFailedDownloadPreservesExisting(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantReq int
		detail  string
	}{
		{"404 is final", statusResp(http.StatusNotFound), 1, "HTTP 404"},
		{"503 exhausts the budget", statusResp(http.StatusServiceUnavailable), 3, "HTTP 503"},
		{"redirect is not followed", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.example.com/x"+presignedQuery, http.StatusFound)
		}, 1, "HTTP 302"},
		{"mid-body error", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = io.WriteString(w, "partial")
		}, 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := loggedInTLS(t)
			u := servePresigned(f, "resume", tt.handler)
			serveDocuments(f, 2001, docsJSON(docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: u}))
			dir := t.TempDir()
			dst := filepath.Join(dir, "2001-resume-11.pdf")
			if err := os.WriteFile(dst, []byte("previous"), 0o600); err != nil {
				t.Fatal(err)
			}
			rows, stderr, err := run(t, f, "", "--trace", "application", "documents", "2001", "--out", dir)
			wantExit(t, err, output.ExitGeneral, "")
			assertNoPresignedLeak(t, rows, stderr)
			if len(rows) != 2 {
				t.Fatalf("rows %v", rows)
			}
			row := rows[0]
			for k, v := range map[string]any{"input": "2001", "application_id": 2001.0, "document_id": 11.0, "type": "resume", "error": "download_failed"} {
				if row[k] != v {
					t.Errorf("%s = %v, want %v", k, row[k], v)
				}
			}
			detail, _ := row["detail"].(string)
			if detail == "" || (tt.detail != "" && detail != tt.detail) {
				t.Errorf("detail %q, want %q", detail, tt.detail)
			}
			if row["hint"] == nil || row["path"] != nil || row["bytes"] != nil {
				t.Errorf("row %v", row)
			}
			if m := meta(t, rows); m["error_count"] != 1.0 {
				t.Errorf("trailer %v", m)
			}
			if got, _ := os.ReadFile(dst); string(got) != "previous" {
				t.Errorf("destination changed: %q", got)
			}
			if got := entries(t, dir); len(got) != 1 {
				t.Errorf("temp file left behind: %v", got)
			}
			if f.count("/files/resume") != tt.wantReq {
				t.Errorf("%d download requests, want %d", f.count("/files/resume"), tt.wantReq)
			}
		})
	}
}

func TestApplicationDocumentsTransportErrorNeverLeaksURL(t *testing.T) {
	f := loggedInTLS(t)
	closed := httptest.NewTLSServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	serveDocuments(f, 2001, docsJSON(docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: closedURL + "/files/resume" + presignedQuery}))
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "--trace", "application", "documents", "2001", "--out", dir)
	wantExit(t, err, output.ExitGeneral, "")
	assertNoPresignedLeak(t, rows, stderr)
	if rows[0]["error"] != "download_failed" || rows[0]["detail"] == "" {
		t.Fatalf("row %v", rows[0])
	}
	if strings.Contains(stderr, closedURL) || strings.Contains(fmt.Sprint(rows[0]["detail"]), closedURL) {
		t.Fatalf("output carries the URL: %v\n%s", rows[0], stderr)
	}
	if got := entries(t, dir); len(got) != 0 {
		t.Fatalf("files written: %v", got)
	}
}

func TestApplicationDocumentsRetriesThenSucceeds(t *testing.T) {
	f := loggedInTLS(t)
	var calls atomic.Int32
	u := servePresigned(f, "resume", func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	})
	serveDocuments(f, 2001, docsJSON(docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: u}))
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "application", "documents", "2001", "--out", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if rows[0]["bytes"] != 2.0 {
		t.Fatalf("row %v", rows[0])
	}
	reqs := f.seen()
	var presigned []seenRequest
	for _, r := range reqs {
		if r.Path == "/files/resume" {
			presigned = append(presigned, r)
		}
	}
	if len(presigned) != 2 || presigned[0].Query.Encode() != presigned[1].Query.Encode() {
		t.Fatalf("presigned requests %+v", presigned)
	}
}

func TestApplicationDocumentsVirusStatusBlocksDownload(t *testing.T) {
	f := loggedInTLS(t)
	u := servePresigned(f, "resume", fileBody("x"))
	serveDocuments(f, 2001, docsJSON(
		docFixture{id: 11, typ: "resume", ext: "pdf", virus: "pending", downloadURL: u},
		docFixture{id: 12, typ: "resume", ext: "pdf", virus: "", downloadURL: u},
	))
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "application", "documents", "2001", "--out", dir)
	wantExit(t, err, output.ExitGeneral, "")
	assertNoPresignedLeak(t, rows, stderr)
	if len(rows) != 3 {
		t.Fatalf("rows %v", rows)
	}
	for i, virus := range []string{"pending", ""} {
		row := rows[i]
		for k, v := range map[string]any{"input": "2001", "application_id": 2001.0, "document_id": float64(11 + i), "type": "resume", "virus_status": virus, "error": "document_not_downloadable"} {
			if row[k] != v {
				t.Errorf("row %d %s = %v, want %v", i, k, row[k], v)
			}
		}
		if row["detail"] == nil || row["hint"] == nil || row["path"] != nil {
			t.Errorf("row %d %v", i, row)
		}
	}
	if m := meta(t, rows); m["error_count"] != 2.0 {
		t.Fatalf("trailer %v", m)
	}
	if f.count("/files/resume") != 0 {
		t.Fatal("an uncleared document was requested")
	}
	if got := entries(t, dir); len(got) != 0 {
		t.Fatalf("files written: %v", got)
	}
}

func TestApplicationDocumentsMixedResultKeepsOrderAndCounts(t *testing.T) {
	f := loggedInTLS(t)
	okURL := servePresigned(f, "ok", fileBody("fine"))
	goneURL := servePresigned(f, "gone", statusResp(http.StatusNotFound))
	serveDocuments(f, 2001, docsJSON(
		docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: okURL},
		docFixture{id: 12, typ: "cover_letter", ext: "pdf", virus: "no_virus_detected", downloadURL: goneURL},
		docFixture{id: 13, typ: "other", ext: "txt", virus: "infected", downloadURL: okURL},
		docFixture{id: 14, typ: "other", ext: "txt", virus: "no_virus_detected"}, // no downloadUrl
		docFixture{id: 15, typ: "other", ext: "txt", virus: "no_virus_detected", downloadURL: "http://insecure.example.com/x"},
	))
	serveDocuments(f, 2002, docsJSON(docFixture{id: 21, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: okURL}))
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "application", "documents", "2001", "9999", "2002", "--out", dir)
	wantExit(t, err, output.ExitGeneral, "")
	assertNoPresignedLeak(t, rows, stderr)
	wantErrs := []string{"", "download_failed", "document_not_downloadable", "download_failed", "download_failed", "application_not_found", ""}
	wantIDs := []float64{11, 12, 13, 14, 15, 0, 21}
	if len(rows) != len(wantErrs)+1 {
		t.Fatalf("got %d rows: %v", len(rows), rows)
	}
	for i, want := range wantErrs {
		got, _ := rows[i]["error"].(string)
		if got != want {
			t.Errorf("row %d error %q, want %q", i, got, want)
		}
		if wantIDs[i] != 0 && rows[i]["document_id"] != wantIDs[i] {
			t.Errorf("row %d document_id %v, want %v", i, rows[i]["document_id"], wantIDs[i])
		}
	}
	if rows[5]["input"] != "9999" {
		t.Errorf("row 5 %v", rows[5])
	}
	if m := meta(t, rows); m["error_count"] != 5.0 || m["has_more"] != false {
		t.Fatalf("trailer %v", m)
	}
	if got := entries(t, dir); len(got) != 2 {
		t.Fatalf("out dir holds %v", got)
	}
	// Documents 11 and 21 were fetched; the infected 13 sharing the same
	// URL was not, nor was anything for 14 or 15.
	if f.count("/files/ok") != 2 || f.count("/files/gone") != 1 {
		t.Fatalf("download requests: ok=%d gone=%d", f.count("/files/ok"), f.count("/files/gone"))
	}
}

func TestApplicationDocumentsTimeoutReportsFilesWritten(t *testing.T) {
	f := loggedInTLS(t)
	okURL := servePresigned(f, "ok", fileBody("fine"))
	hangURL := servePresigned(f, "hang", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	serveDocuments(f, 2001, docsJSON(
		docFixture{id: 11, typ: "resume", ext: "pdf", virus: "no_virus_detected", downloadURL: okURL},
		docFixture{id: 12, typ: "resume", ext: "pdf", virus: "", downloadURL: okURL},
		docFixture{id: 13, typ: "cover_letter", ext: "pdf", virus: "no_virus_detected", downloadURL: hangURL},
		docFixture{id: 14, typ: "other", ext: "txt", virus: "no_virus_detected", downloadURL: okURL},
	))
	serveDocuments(f, 2002, "[]")
	dir := t.TempDir()
	rows, stderr, err := run(t, f, "", "--trace", "--timeout", "2s", "application", "documents", "2001", "2002", "--out", dir)
	wantExit(t, err, output.ExitGeneral, "timeout")
	assertNoPresignedLeak(t, rows, stderr)
	// The written file and the uncleared one are reported, then the trailer.
	if len(rows) != 3 || rows[0]["document_id"] != 11.0 || rows[0]["path"] == nil || rows[1]["error"] != "document_not_downloadable" {
		t.Fatalf("rows %v", rows)
	}
	if m := meta(t, rows); m["error"] != "timeout" || m["error_count"] != 2.0 {
		t.Fatalf("trailer %v", m)
	}
	if got := entries(t, dir); len(got) != 1 || got[0] != "2001-resume-11.pdf" {
		t.Fatalf("out dir holds %v, want only the completed file", got)
	}
	if f.count("/files/ok") != 1 || f.count("/candidate_profiles/2002/documents") != 0 {
		t.Fatalf("run continued after the timeout: %+v", f.seen())
	}
}

func TestApplicationDocumentsFlagErrorsBeforeAnyRequest(t *testing.T) {
	tests := []struct {
		name string
		argv func(dir string) []string
	}{
		{"unknown --type", func(string) []string { return []string{"--type", "transcript"} }},
		{"--out is a file", func(dir string) []string {
			p := filepath.Join(dir, "file")
			os.WriteFile(p, []byte("x"), 0o600)
			return []string{"--out", p}
		}},
		{"--out under a file", func(dir string) []string {
			p := filepath.Join(dir, "file")
			os.WriteFile(p, []byte("x"), 0o600)
			return []string{"--out", filepath.Join(p, "sub")}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := loggedInTLS(t)
			serveDocuments(f, 2001, "[]")
			rows, stderr, err := run(t, f, "", append([]string{"application", "documents", "2001"}, tt.argv(t.TempDir())...)...)
			oErr := wantExit(t, err, output.ExitGeneral, "invalid_flags")
			if oErr.Hint == "" || oErr.Detail == "" {
				t.Fatalf("%+v", oErr)
			}
			if len(rows) != 0 || stderr != "" {
				t.Fatalf("output before the flag error: %v %q", rows, stderr)
			}
			if len(f.seen()) != 0 {
				t.Fatalf("requests sent: %+v", f.seen())
			}
		})
	}
}

func TestApplicationDocumentsEmptyAndParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		status  int
		wantErr string
	}{
		{"empty list", "[]", 200, ""},
		{"null body", "null", 200, "parse_error"},
		{"object body", `{"documents":[]}`, 200, "parse_error"},
		{"missing id", `[{"type":"resume"}]`, 200, "parse_error"},
		{"missing type", `[{"id":1}]`, 200, "parse_error"},
		{"string id", `[{"id":"1","type":"resume"}]`, 200, "parse_error"},
		{"not found", "", 404, "application_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := loggedInTLS(t)
			if tt.status == 200 {
				serveDocuments(f, 2001, tt.body)
			} else {
				f.handle("/candidate_profiles/2001/documents", statusResp(tt.status))
			}
			rows, stderr, err := run(t, f, "", "application", "documents", "2001", "--out", t.TempDir())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("%v\n%s", err, stderr)
				}
				if len(rows) != 1 || meta(t, rows)["error_count"] != nil {
					t.Fatalf("rows %v", rows)
				}
				return
			}
			wantExit(t, err, output.ExitGeneral, "")
			if len(rows) != 2 || rows[0]["error"] != tt.wantErr || rows[0]["input"] != "2001" {
				t.Fatalf("rows %v", rows)
			}
			if meta(t, rows)["error_count"] != 1.0 {
				t.Fatalf("trailer %v", meta(t, rows))
			}
		})
	}
}

func TestApplicationDocumentsForbiddenIsFatal(t *testing.T) {
	f := loggedInTLS(t)
	f.handle("/candidate_profiles/2001/documents", statusResp(http.StatusForbidden))
	serveDocuments(f, 2002, "[]")
	rows, _, err := run(t, f, "", "application", "documents", "2001", "2002")
	wantExit(t, err, output.ExitGeneral, "forbidden")
	if len(rows) != 1 || meta(t, rows)["error"] != "forbidden" {
		t.Fatalf("rows %v", rows)
	}
	if f.count("/candidate_profiles/2002/documents") != 0 {
		t.Fatal("run continued after forbidden")
	}
}

func TestApplicationDocumentsNotAuthed(t *testing.T) {
	f := newFakeGreenhouseTLS(t)
	loggedIn(t, f, isolate(t), "stale-session")
	serveDocuments(f, 2001, "[]")
	_, _, err := run(t, f, "", "application", "documents", "2001")
	wantExit(t, err, output.ExitAuth, "not_authed")
}

func TestApplicationDocumentsInvalidID(t *testing.T) {
	f := loggedInTLS(t)
	rows, _, err := run(t, f, "", "application", "documents", "abc")
	wantExit(t, err, output.ExitGeneral, "")
	if rows[0]["error"] != "invalid_application_id" || len(f.seen()) != 0 {
		t.Fatalf("rows %v requests %+v", rows, f.seen())
	}
}
