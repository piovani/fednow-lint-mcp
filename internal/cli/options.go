package cli

import (
	"flag"
	"io"
)

type options struct {
	schemaDir string
	version   bool
	json      bool
	words     []string // the command followed by its file names
}

// parse accepts flags before and after the command and file names.
func parse(args []string, schemaDir string) (options, error) {
	opts := options{schemaDir: schemaDir}
	fs := flag.NewFlagSet("fednow-lint-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.schemaDir, "schemas", opts.schemaDir, "")
	fs.BoolVar(&opts.version, "version", false, "")
	fs.BoolVar(&opts.json, "json", false, "")

	for {
		if err := fs.Parse(args); err != nil {
			return options{}, err
		}
		if fs.NArg() == 0 {
			return opts, nil
		}
		opts.words = append(opts.words, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// serving reports whether no command was given, which means: run the MCP server.
func (o options) serving() bool { return len(o.words) == 0 }

// understood reports whether the command and flags make sense together.
func (o options) understood() bool {
	if o.serving() {
		return !o.json
	}
	return o.words[0] == "validate" && len(o.words) > 1
}

func (o options) files() []string { return o.words[1:] }
