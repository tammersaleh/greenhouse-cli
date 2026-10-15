package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/api"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// ApplicationDocumentsCmd lists an application's files and, with --out,
// downloads them.
type ApplicationDocumentsCmd struct {
	Applications []string `arg:"" name:"app" help:"Application id."`
	Type         string   `help:"Only documents of this type: resume, cover_letter, other."`
	Out          string   `help:"Directory to download into (created 0700 if missing). Files are <app>-<type>-<id>.<ext>."`
}

// Run reads /candidate_profiles/<app>/documents (keyed by application id,
// so no resolver call) and, with --out, streams each cleared document's
// presigned URL to disk through the cookie-less download client. Per
// document failures are inline rows; the run continues.
func (c *ApplicationDocumentsCmd) Run(cli *CLI) error {
	if c.Type != "" && !slices.Contains(greenhouse.DocumentTypes, c.Type) {
		return InvalidFlags(fmt.Sprintf("unknown --type %q", c.Type), "Use --type "+strings.Join(greenhouse.DocumentTypes, ", ")+", or drop it for every document.")
	}
	dir, err := prepareOutDir(c.Out)
	if err != nil {
		return err
	}
	return runInfo(cli, c.Applications, infoSpec{
		parse: parseApplicationID,
		fetch: func(ctx context.Context, client *api.Client, in string, app int64) (infoResult, error) {
			var docs *[]greenhouse.Document
			if err := client.GetJSON(ctx, greenhouse.DocumentsPath(app), &docs); err != nil {
				return infoResult{}, err
			}
			if err := greenhouse.ValidateDocuments(docs); err != nil {
				return infoResult{}, err
			}
			res := infoResult{}
			for _, d := range greenhouse.FilterDocuments(*docs, c.Type) {
				row := greenhouse.NewDocumentRow(in, app, d)
				if dir == "" {
					res.rows = append(res.rows, row)
					continue
				}
				if d.VirusStatus != greenhouse.DocumentVirusClean {
					res.rows = append(res.rows, documentError(row, "document_not_downloadable",
						fmt.Sprintf("virus_status is %q, not %q", d.VirusStatus, greenhouse.DocumentVirusClean),
						"Greenhouse has not cleared this file. Wait for the scan or open it in the Greenhouse UI.", true))
					res.errorCount++
					continue
				}
				n, path, err := downloadDocument(ctx, client, dir, app, d)
				if err != nil {
					if ctx.Err() != nil {
						// Fatal, but the rows so far name the files on disk.
						return res, err
					}
					res.rows = append(res.rows, documentError(row, "download_failed", err.Error(),
						"Rerun; the listing issues a fresh presigned link each time.", false))
					res.errorCount++
					continue
				}
				row.Path, row.Bytes = path, &n
				res.rows = append(res.rows, row)
			}
			return res, nil
		},
		notFound: applicationNotFound,
		fatal:    func(e *output.Error) bool { return e.Err == "forbidden" },
		lead:     []string{"input", "application_id"},
	})
}

// prepareOutDir resolves --out to an absolute path and creates it (0700)
// when missing. An existing non-directory or a creation failure is
// invalid_flags, before any request. An empty --out returns "".
func prepareOutDir(out string) (string, error) {
	if out == "" {
		return "", nil
	}
	dir, err := filepath.Abs(out)
	if err != nil {
		return "", InvalidFlags(fmt.Sprintf("--out %q: %v", out, err), "Pass a directory path.")
	}
	info, err := os.Stat(dir)
	switch {
	case err == nil && !info.IsDir():
		return "", InvalidFlags(fmt.Sprintf("--out %q exists and is not a directory", dir), "Pass a directory path.")
	case err == nil:
		return dir, nil
	case !errors.Is(err, os.ErrNotExist):
		return "", InvalidFlags(fmt.Sprintf("--out %q: %v", dir, err), "Pass a directory path that is readable.")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", InvalidFlags(fmt.Sprintf("--out %q could not be created: %v", dir, err), "Pass a directory path that can be created.")
	}
	return dir, nil
}

// downloadDocument streams one presigned URL into a temp file in dir and
// renames it to the document's deterministic name once the copy is
// complete. On any failure the temp file is removed and an existing
// destination is left untouched. The error never carries the URL.
func downloadDocument(ctx context.Context, client *api.Client, dir string, app int64, d greenhouse.Document) (int64, string, error) {
	target := filepath.Join(dir, greenhouse.DocumentFileName(app, d))
	if filepath.Dir(target) != dir {
		return 0, "", errors.New("target path escapes the output directory")
	}
	tmp, err := os.CreateTemp(dir, ".greenhouse-*.part")
	if err != nil {
		return 0, "", fmt.Errorf("creating a temp file: %w", err)
	}
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}
	n, err := client.Download(ctx, d.DownloadURL, tmp)
	if err != nil {
		cleanup()
		return 0, "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return 0, "", fmt.Errorf("closing the temp file: %w", err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		_ = os.Remove(tmp.Name())
		return 0, "", fmt.Errorf("moving into place: %w", err)
	}
	return n, target, nil
}

// documentError is the inline row for a document that was not downloaded:
// the error fields plus the document's identity.
func documentError(row greenhouse.DocumentRow, code, detail, hint string, withVirus bool) map[string]any {
	item := (&output.Error{Err: code, Detail: detail, Hint: hint, Input: row.Input}).AsItem()
	item["application_id"] = row.ApplicationID
	item["document_id"] = row.DocumentID
	item["type"] = row.Type
	if withVirus {
		item["virus_status"] = row.VirusStatus
	}
	return item
}
