// Command fednow-lint-mcp checks ISO 20022 messages, as an MCP server on stdio
// or from the command line.
package main

import (
	"context"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/cli"
	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

// buildVersion falls back to the module version, which "go install ...@vX" records.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return version
}

type loader func(dir string) (validator.Validator, error)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, load))
}

// run connects the command line to the process it runs in.
func run(ctx context.Context, args []string, stdin io.ReadCloser, stdout, stderr io.Writer, load loader) int {
	program := cli.Program{
		Version:   buildVersion(),
		SchemaDir: os.Getenv("FEDNOW_LINT_SCHEMAS"),
		Load:      load,
		Stdin:     stdin,
		Stdout:    stdout,
		Stderr:    stderr,
	}
	return program.Run(ctx, args)
}
