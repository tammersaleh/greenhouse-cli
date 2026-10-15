package cmd

import (
	"errors"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/greenhouse"
	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

func asOutputError(err error, target **output.Error) bool {
	return errors.As(err, target)
}

func asParseError(err error, target **greenhouse.ParseError) bool {
	return errors.As(err, target)
}

// InvalidFlags is returned for flag combinations the command rejects.
func InvalidFlags(detail, hint string) *output.Error {
	return &output.Error{Err: "invalid_flags", Detail: detail, Hint: hint, Code: output.ExitGeneral}
}
