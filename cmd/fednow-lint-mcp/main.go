// Command fednow-lint-mcp checks ISO 20022 messages, as an MCP server on stdio
// or from the command line.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/piovani/fednow-lint-mcp/internal/mcpserver"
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

type loader func(dir string) (validator.Validator, error)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, load))
}

type options struct {
	schemas string
	version bool
	json    bool
}

func run(ctx context.Context, args []string, stdin io.ReadCloser, stdout, stderr io.Writer, load loader) int {
	opts := options{schemas: os.Getenv("FEDNOW_LINT_SCHEMAS")}
	words, err := parse(args, &opts)
	switch {
	case errors.Is(err, flag.ErrHelp):
		_, _ = io.WriteString(stderr, usage)
		return exitOK
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "%v\n%s", err, usage)
		return exitError
	case opts.version:
		_, _ = fmt.Fprintln(stdout, buildVersion())
		return exitOK
	}

	serving := len(words) == 0
	if !serving && (words[0] != "validate" || len(words) == 1) || serving && opts.json {
		_, _ = io.WriteString(stderr, usage)
		return exitError
	}

	v, err := load(opts.schemas)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "cannot load schemas: %v\n", err)
		return exitError
	}
	for _, s := range v.Schemas() {
		if s.Error != "" {
			_, _ = fmt.Fprintf(stderr, "warning: schema %s was not loaded: %s\n", s.File, s.Error)
		}
	}
	if serving {
		return serve(ctx, v, stdin, stdout, stderr)
	}
	if len(v.Schemas()) == 0 {
		_, _ = fmt.Fprintln(stderr, mcpserver.NoSchemasHint)
		return exitError
	}
	return validateFiles(ctx, v, words[1:], opts.json, stdout, stderr)
}

// parse accepts flags before and after the command and file names.
func parse(args []string, opts *options) ([]string, error) {
	fs := flag.NewFlagSet("fednow-lint-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.schemas, "schemas", opts.schemas, "")
	fs.BoolVar(&opts.version, "version", false, "")
	fs.BoolVar(&opts.json, "json", false, "")

	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return words, nil
		}
		words = append(words, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func serve(ctx context.Context, v validator.Validator, stdin io.ReadCloser, stdout, stderr io.Writer) int {
	t := &mcp.IOTransport{Reader: stdin, Writer: nopWriteCloser{stdout}}
	if err := mcpserver.New(v, buildVersion()).Run(ctx, t); err != nil {
		// The error is not printed: protocol errors can quote message content.
		_, _ = fmt.Fprintln(stderr, "server stopped: connection error")
		return exitError
	}
	return exitOK
}

type fileReport struct {
	File   string            `json:"file"`
	Result *validator.Result `json:"result,omitempty"`
	Error  string            `json:"error,omitempty"`
}

func validateFiles(ctx context.Context, v validator.Validator, paths []string, asJSON bool, stdout, stderr io.Writer) int {
	code := exitOK
	reports := make([]fileReport, 0, len(paths))
	for _, path := range paths {
		report := fileReport{File: path}
		result, err := validateFile(ctx, v, path)
		switch {
		case err != nil:
			report.Error = err.Error()
			code = exitError
		case !result.ISO20022Valid:
			report.Result = &result
			code = max(code, exitInvalid)
		default:
			report.Result = &result
		}
		reports = append(reports, report)
	}

	if err := write(stdout, stderr, reports, asJSON); err != nil {
		_, _ = fmt.Fprintf(stderr, "cannot write results: %v\n", err)
		return exitError
	}
	return code
}

func validateFile(ctx context.Context, v validator.Validator, path string) (validator.Result, error) {
	data, err := mcpserver.ReadMessageFile(path)
	if err != nil {
		return validator.Result{}, err
	}
	r, err := v.Validate(ctx, data)
	if err != nil {
		return validator.Result{}, fmt.Errorf("%s: %w", path, err)
	}
	return mcpserver.Normalize(r), nil
}

func write(stdout, stderr io.Writer, reports []fileReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(reports)
	}
	for _, r := range reports {
		var err error
		if r.Result == nil {
			_, err = fmt.Fprintf(stderr, "error: %s\n", r.Error)
		} else {
			_, err = fmt.Fprintf(stdout, "%s\n%s\n\n", r.File, mcpserver.Text(*r.Result))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
