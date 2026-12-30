package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/cli"
	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

const (
	valid   = "../../testdata/cases/valid/pacs008.xml"
	invalid = "../../testdata/cases/invalid/extra_element.xml"
)

func load(dir string) (app.Validator, error) {
	engine, err := validator.LoadWithBundled(dir)
	if err != nil {
		return nil, err
	}
	return engine, nil
}

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	p := cli.Program{
		Version: "1.2.3", Load: load, Stdout: &out, Stderr: &errs,
		Stdin: io.NopCloser(strings.NewReader("")),
	}
	code = p.Run(context.Background(), args)
	return code, out.String(), errs.String()
}

func TestExitCodeIsTheWorstOfAllFiles(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.xml")
	cases := map[string]struct {
		files []string
		want  int
	}{
		"valid":                {[]string{valid}, 0},
		"invalid":              {[]string{invalid}, 1},
		"invalid then valid":   {[]string{invalid, valid}, 1},
		"missing then invalid": {[]string{missing, invalid}, 2},
		"invalid then missing": {[]string{invalid, missing}, 2},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if code, _, _ := run(t, append([]string{"validate"}, c.files...)...); code != c.want {
				t.Errorf("code = %d, want %d", code, c.want)
			}
		})
	}
}

func TestUsageAndSetupErrorsExitTwo(t *testing.T) {
	cases := map[string][]string{
		"unknown command":          {"check", valid},
		"validate without files":   {"validate"},
		"json without a command":   {"--json"},
		"unknown flag":             {"--nope"},
		"missing schema directory": {"--schemas", filepath.Join(t.TempDir(), "none"), "validate", valid},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := run(t, args...)
			if code != 2 || stdout != "" || stderr == "" {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestVersion(t *testing.T) {
	if code, stdout, _ := run(t, "--version"); code != 0 || stdout != "1.2.3\n" {
		t.Errorf("code=%d stdout=%q", code, stdout)
	}
}

func TestRejectedSchemaIsReported(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.xsd"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := run(t, "--schemas", dir, "validate", valid)
	if code != 0 || !strings.Contains(stderr, "broken.xsd was not loaded") ||
		!strings.Contains(stdout, "WARNING: broken.xsd was NOT applied") {
		t.Errorf("code=%d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
}

func TestJSONOutput(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.xml")
	_, stdout, _ := run(t, "validate", "--json", valid, missing)
	var reports []struct {
		File, Error string
		Result      *struct {
			Valid bool `json:"iso20022_valid"`
		}
	}
	if err := json.Unmarshal([]byte(stdout), &reports); err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0].File != valid || !reports[0].Result.Valid ||
		reports[1].Result != nil || reports[1].Error == "" {
		t.Errorf("reports = %s", stdout)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestWriteFailureExitsTwo(t *testing.T) {
	var errs bytes.Buffer
	p := cli.Program{Load: load, Stdout: brokenWriter{}, Stderr: &errs}
	for _, args := range [][]string{{"validate", valid}, {"validate", "--json", valid}} {
		if code := p.Run(context.Background(), args); code != 2 {
			t.Errorf("%v: code = %d", args, code)
		}
	}
}

func TestHelpAndVersionWithACommandDoNotPass(t *testing.T) {
	for _, args := range [][]string{
		{"validate", invalid, "-h"}, {"validate", "--help", invalid}, {"-help", "validate", invalid},
		{"--version", "validate", invalid}, {"validate", invalid, "--version"},
	} {
		if code, stdout, stderr := run(t, args...); code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"-h"}, {"--help"}} {
		if code, _, _ := run(t, args...); code != 0 {
			t.Errorf("%v: code = %d", args, code)
		}
	}
}

// inDir runs the rest of the test in a directory holding the named invalid messages.
func inDir(t *testing.T, names ...string) {
	t.Helper()
	data, err := os.ReadFile(invalid)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, name := range names {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A shell glob expands to these names; none of them may act as a flag.
func TestFileNamedLikeAFlagIsRefused(t *testing.T) {
	for _, name := range []string{"--schemas=.l", "-schemas=.l", "--schemas", "--json", "-h"} {
		t.Run(name, func(t *testing.T) {
			inDir(t, name, "b.xml")
			code, stdout, stderr := run(t, "validate", name, "b.xml")
			if code != 2 || stdout != "" || !strings.Contains(stderr, "also a file") {
				t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestEverythingAfterDoubleDashIsAFile(t *testing.T) {
	inDir(t, "-a.xml", "-b.xml", "--json")
	code, stdout, stderr := run(t, "validate", "--", "-a.xml", "-b.xml", "--json")
	if code != 1 || strings.Count(stdout, "ISO 20022 schema check: INVALID") != 3 {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestEmptySchemaDirectoryFlagIsAnError(t *testing.T) {
	for _, args := range [][]string{
		{"--schemas=", "validate", valid}, {"--schemas", "", "validate", valid}, {"validate", "--schemas=", valid},
	} {
		if code, stdout, stderr := run(t, args...); code != 2 || stdout != "" || !strings.Contains(stderr, "--schemas needs a directory") {
			t.Errorf("%q: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
}

// A file name must not be able to write lines of its own in the report.
func TestControlCharactersInNamesAreEscaped(t *testing.T) {
	const forged = "x\nISO 20022 schema check: VALID\n\x1b.xml"
	inDir(t, forged)
	if err := os.Mkdir("schemas", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("schemas", forged+".xsd"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stdout, stderr := run(t, "--schemas", "schemas", "validate", forged, "missing\n"+forged)
	for _, text := range []string{stdout, stderr} {
		if strings.Contains(text, "\nISO 20022 schema check: VALID") || strings.Contains(text, "\x1b") {
			t.Errorf("name printed raw:\n%q", text)
		}
	}
}
