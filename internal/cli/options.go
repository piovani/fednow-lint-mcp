package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

type options struct {
	schemaDir string
	version   bool
	help      bool
	json      bool
	words     []string // the command followed by its file names
}

// parse accepts flags before and after the command and file names, up to "--".
func parse(args []string, schemaDir string) (options, error) {
	opts := options{schemaDir: schemaDir}
	fs := flag.NewFlagSet("fednow-lint-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.schemaDir, "schemas", opts.schemaDir, "")
	fs.BoolVar(&opts.version, "version", false, "")
	fs.BoolVar(&opts.help, "help", false, "")
	fs.BoolVar(&opts.help, "h", false, "")
	fs.BoolVar(&opts.json, "json", false, "")

	for {
		if err := fs.Parse(args); err != nil {
			return options{}, err
		}
		flags := args[:len(args)-fs.NArg()]
		if len(opts.words) > 0 {
			if err := notFiles(flags); err != nil {
				return options{}, err
			}
		}
		if len(flags) > 0 && flags[len(flags)-1] == "--" {
			opts.words = append(opts.words, fs.Args()...)
			return opts, opts.check(fs)
		}
		if fs.NArg() == 0 {
			return opts, opts.check(fs)
		}
		opts.words = append(opts.words, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// notFiles refuses a flag after the command that is also the name of a file: a shell
// glob expands to such names, and one of them could swap the schemas in use.
func notFiles(flags []string) error {
	for _, arg := range flags {
		if arg == "--" || !strings.HasPrefix(arg, "-") {
			continue
		}
		if _, err := os.Lstat(arg); err == nil {
			return fmt.Errorf("%q is a flag but also a file: write ./%s for the file", arg, arg)
		}
	}
	return nil
}

// check keeps a command from succeeding without doing what was asked.
func (o options) check(fs *flag.FlagSet) error {
	emptyDir := false
	fs.Visit(func(f *flag.Flag) { emptyDir = emptyDir || (f.Name == "schemas" && f.Value.String() == "") })
	if emptyDir {
		return errors.New("--schemas needs a directory")
	}
	if len(o.words) > 0 && (o.help || o.version) {
		return errors.New("--help and --version cannot be combined with a command")
	}
	return nil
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
