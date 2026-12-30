package main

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

	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

// fake marks a message valid when it contains "good" and errors on "boom".
type fake struct{ empty bool }

func (fake) Validate(_ context.Context, xml []byte) (validator.Result, error) {
	if bytes.Contains(xml, []byte("boom")) {
		return validator.Result{}, errors.New("engine failed")
	}
	return validator.Result{ISO20022Valid: bytes.Contains(xml, []byte("good"))}, nil
}

func (f fake) Schemas() []validator.SchemaInfo {
	if f.empty {
		return nil
	}
	return []validator.SchemaInfo{{MessageType: "x"}}
}

func runCLI(t *testing.T, v fake, stdin string, args ...string) (code int, stdout, stderr string, dir string) {
	t.Helper()
	var out, errw bytes.Buffer
	load := func(d string) (validator.Validator, error) {
		dir = d
		if d == "bad" {
			return nil, errors.New("unsupported construct")
		}
		return v, nil
	}
	code = run(t.Context(), args, io.NopCloser(strings.NewReader(stdin)), &out, &errw, load)
	return code, out.String(), errw.String(), dir
}

func files(t *testing.T, contents ...string) []string {
	t.Helper()
	d := t.TempDir()
	var paths []string
	for _, c := range contents {
		p := filepath.Join(d, c+".xml")
		if err := os.WriteFile(p, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

func TestValidateExitCodes(t *testing.T) {
	f := files(t, "good", "bad", "boom")
	good, bad, boom := f[0], f[1], f[2]
	for name, tc := range map[string]struct {
		args []string
		v    fake
		want int
	}{
		"valid":           {[]string{"validate", good}, fake{}, 0},
		"invalid":         {[]string{"validate", good, bad}, fake{}, 1},
		"engine error":    {[]string{"validate", bad, boom}, fake{}, 2},
		"missing file":    {[]string{"validate", good + ".nope"}, fake{}, 2},
		"no files":        {[]string{"validate"}, fake{}, 2},
		"no schemas":      {[]string{"validate", good}, fake{empty: true}, 2},
		"load error":      {[]string{"--schemas", "bad", "validate", good}, fake{}, 2},
		"unknown flag":    {[]string{"--nope"}, fake{}, 2},
		"unknown command": {[]string{"nope"}, fake{}, 2},
		"help":            {[]string{"--help"}, fake{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, stderr, _ := runCLI(t, tc.v, "", tc.args...)
			if code != tc.want {
				t.Errorf("code = %d, want %d; stderr %s", code, tc.want, stderr)
			}
			if tc.want == 2 && stderr == "" && name != "engine error" {
				t.Error("no explanation on stderr")
			}
		})
	}
}

func TestValidateOutput(t *testing.T) {
	f := files(t, "good", "bad")
	_, stdout, _, _ := runCLI(t, fake{}, "", "validate", f[0], f[1])
	for _, s := range []string{f[0], f[1], "VALID", "INVALID", validator.Notice} {
		if !strings.Contains(stdout, s) {
			t.Errorf("stdout lacks %q:\n%s", s, stdout)
		}
	}

	// --json is accepted before or after the file names.
	_, stdout, _, _ = runCLI(t, fake{}, "", "validate", f[0], "--json", f[0]+".nope")
	var got []struct {
		File   string            `json:"file"`
		Result *validator.Result `json:"result"`
		Error  string            `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	if len(got) != 2 || got[0].Result == nil || !got[0].Result.ISO20022Valid || got[1].Error == "" || got[1].Result != nil {
		t.Errorf("got %s", stdout)
	}
	if !strings.Contains(stdout, `"issues": []`) {
		t.Errorf("issues not []: %s", stdout)
	}
}

func TestSchemasFlagAndEnv(t *testing.T) {
	f := files(t, "good")
	t.Setenv("FEDNOW_LINT_SCHEMAS", "from-env")
	if _, _, _, dir := runCLI(t, fake{}, "", "validate", f[0]); dir != "from-env" {
		t.Errorf("dir = %q", dir)
	}
	if _, _, _, dir := runCLI(t, fake{}, "", "--schemas", "from-flag", "validate", f[0]); dir != "from-flag" {
		t.Errorf("dir = %q", dir)
	}
	if _, _, _, dir := runCLI(t, fake{}, "", "validate", "--schemas=after", f[0]); dir != "after" {
		t.Errorf("dir = %q", dir)
	}
}

func TestVersion(t *testing.T) {
	code, stdout, _, _ := runCLI(t, fake{}, "", "--version")
	if code != 0 || stdout != "dev\n" {
		t.Errorf("code %d stdout %q", code, stdout)
	}
}

func TestServeCleanDisconnect(t *testing.T) {
	code, stdout, stderr, _ := runCLI(t, fake{}, "")
	if code != 0 || stdout != "" {
		t.Errorf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestServeBadInputDoesNotLogContent(t *testing.T) {
	code, stdout, stderr, _ := runCLI(t, fake{}, "SECRET not json\n")
	if code == 0 || stdout != "" || strings.Contains(stderr, "SECRET") {
		t.Errorf("code %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestLoadWithoutSchemas(t *testing.T) {
	v, err := load("")
	if err != nil || v == nil {
		t.Fatalf("load: %v", err)
	}
}
