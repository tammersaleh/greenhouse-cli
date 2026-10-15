// Command greenhouse is a read-only CLI for Greenhouse hiring pipelines.
package main

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/alecthomas/kong"
	"github.com/tammersaleh/greenhouse-cli/v2/cmd"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

func main() {
	var cli cmd.CLI
	ctx := kong.Parse(&cli,
		kong.Name("greenhouse"),
		kong.Description("Read-only CLI for Greenhouse hiring pipelines. JSONL output."),
		kong.UsageOnError(),
	)

	err := ctx.Run(&cli)
	if err == nil {
		return
	}
	var exitErr *output.ExitError
	if errors.As(err, &exitErr) {
		os.Exit(exitErr.Code)
	}
	var oErr *output.Error
	if errors.As(err, &oErr) {
		_ = json.NewEncoder(os.Stderr).Encode(oErr)
		os.Exit(oErr.Code)
	}
	_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"error": "general_error", "detail": err.Error()})
	os.Exit(output.ExitGeneral)
}
