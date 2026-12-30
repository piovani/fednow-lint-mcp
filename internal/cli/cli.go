// Package cli is the command line of fednow-lint-mcp: it serves MCP on stdio or
// validates the files it is given.
package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/report"
)

// Exit codes.
const (
	exitOK      = 0
	exitInvalid = 1
	exitError   = 2
)

const usage = `Usage:
  fednow-lint-mcp [--schemas DIR]                            run the MCP server on stdio
  fednow-lint-mcp [--schemas DIR] validate [--json] FILE...  check files
  fednow-lint-mcp --version

validate exits 0 when all files are valid, 1 when any is invalid, 2 on usage or setup errors.
ISO 20022 XSD validation only; FedNow rules are NOT checked.
`

// Program is what the command line needs from its surroundings.
type Program struct {
	Version   string
	SchemaDir string // used when --schemas is absent
	Load      func(dir string) (app.Validator, error)
	Stdin     io.ReadCloser
	Stdout    io.Writer
	Stderr    io.Writer
}

// Run executes one invocation and returns its exit code.
func (p Program) Run(ctx context.Context, args []string) int {
	opts, err := parse(args, p.SchemaDir)
	switch {
	case err != nil:
		p.complain(fmt.Sprintf("%v\n%s", err, usage))
		return exitError
	case opts.help:
		p.complain(usage)
		return exitOK
	case opts.version:
		_, _ = fmt.Fprintln(p.Stdout, p.Version)
		return exitOK
	case !opts.understood():
		p.complain(usage)
		return exitError
	}

	v, err := p.load(opts.schemaDir)
	if err != nil {
		p.complain(fmt.Sprintf("cannot load schemas: %s\n", domain.Printable(err.Error())))
		return exitError
	}
	if opts.serving() {
		return p.serve(ctx, v)
	}
	if len(v.Schemas()) == 0 {
		p.complain(report.NoSchemasHint + "\n")
		return exitError
	}
	return p.validateFiles(ctx, v, opts.files(), opts.json)
}

// load builds the validator and warns about every schema file it rejected.
func (p Program) load(dir string) (app.Validator, error) {
	v, err := p.Load(dir)
	if err != nil {
		return nil, err
	}
	for _, s := range v.Schemas() {
		if s.Error != "" {
			p.complain(fmt.Sprintf("warning: schema %s was not loaded: %s\n", domain.Printable(s.File), domain.Printable(s.Error)))
		}
	}
	return v, nil
}

// complain writes a message to stderr; there is nowhere to report that it failed.
func (p Program) complain(message string) {
	_, _ = io.WriteString(p.Stderr, message)
}
