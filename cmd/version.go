package cmd

import (
	"runtime/debug"

	"github.com/tammersaleh/greenhouse-cli/v2/internal/output"
)

// Version is set at build time via -ldflags. When it is not (go install
// module@version), the module version from the build info is used instead,
// so an installed binary never reports "dev".
var Version = "dev"

// VersionCmd prints the version.
type VersionCmd struct{}

// Run prints one row and a trailer.
func (c *VersionCmd) Run(cli *CLI) error {
	p := cli.NewPrinter()
	if err := p.PrintItem(map[string]any{"version": resolveVersion(Version, debug.ReadBuildInfo)}); err != nil {
		return err
	}
	return p.PrintMeta(output.Meta{})
}

func resolveVersion(ldflag string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if ldflag != "dev" && ldflag != "" {
		return ldflag
	}
	info, ok := readBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	return info.Main.Version
}
