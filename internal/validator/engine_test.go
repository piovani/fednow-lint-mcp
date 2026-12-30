package validator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const testdata = "../../testdata"

func loadTestEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := Load(filepath.Join(testdata, "schemas"))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func validateFile(t *testing.T, e *Engine, path string) (Result, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := e.Validate(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	return result, data
}

func TestCases(t *testing.T) {
	e := loadTestEngine(t)
	raw, err := os.ReadFile(filepath.Join(testdata, "cases", "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{}
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"valid", "invalid"} {
		files, _ := filepath.Glob(filepath.Join(testdata, "cases", kind, "*.xml"))
		if len(files) == 0 {
			t.Fatalf("no %s cases", kind)
		}
		for _, path := range files {
			name := kind + "/" + filepath.Base(path)
			t.Run(name, func(t *testing.T) {
				result, _ := validateFile(t, e, path)
				if result.ISO20022Valid != (kind == "valid") {
					t.Fatalf("valid = %v, issues = %+v", result.ISO20022Valid, result.Issues)
				}
				if result.FedNowRulesChecked || result.Notice != Notice {
					t.Error("result must state that FedNow rules were not checked")
				}
				if kind == "valid" {
					return
				}
				want, ok := expected[name]
				if !ok {
					t.Fatal("case missing from expected.json")
				}
				got := result.Issues[0].Code
				special := got == CodeMalformedXML || got == CodeNoMessage || got == CodeUnknownSchema
				if (want == "SCHEMA" && special) || (want != "SCHEMA" && got != want) {
					t.Errorf("first issue = %+v, want %s", result.Issues[0], want)
				}
			})
		}
	}
}

// TestAgreesWithXmllint compares verdicts with libxml2 on every case that is a bare message.
func TestAgreesWithXmllint(t *testing.T) {
	xmllint, err := exec.LookPath("xmllint")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("xmllint is required in CI")
		}
		t.Skip("xmllint not installed")
	}
	e := loadTestEngine(t)
	bySchema := map[string]string{}
	for _, info := range e.Schemas() {
		bySchema[`xmlns="`+info.Namespace+`"`] = filepath.Join(testdata, "schemas", info.File)
	}
	files, _ := filepath.Glob(filepath.Join(testdata, "cases", "*", "*.xml"))
	compared := 0
	for _, path := range files {
		result, data := validateFile(t, e, path)
		text := string(data)
		// DOCTYPE is rejected by project policy even though libxml2 accepts it.
		if strings.Contains(text, "<!DOCTYPE") || strings.Contains(text, "urn:example:envelope") {
			continue
		}
		for marker, schema := range bySchema {
			if !strings.Contains(text, marker) {
				continue
			}
			err := exec.Command(xmllint, "--noout", "--nonet", "--schema", schema, path).Run()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			compared++
			if (err == nil) != result.ISO20022Valid {
				t.Errorf("%s: xmllint valid=%v, engine valid=%v %+v", path, err == nil, result.ISO20022Valid, result.Issues)
			}
			break
		}
	}
	if compared < 20 {
		t.Fatalf("only %d cases compared", compared)
	}
}

func TestNoSchemas(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		e, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Validate(context.Background(), []byte("<a/>")); !errors.Is(err, ErrNoSchemas) {
			t.Errorf("dir %q: err = %v", dir, err)
		}
		if e.Schemas() == nil {
			t.Error("Schemas must not be nil")
		}
	}
}

func TestLoadRejects(t *testing.T) {
	schema := func(ns string) string {
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + ns +
			`" elementFormDefault="qualified"><xs:element name="Document" type="xs:string"/></xs:schema>`
	}
	iso := schema(namespacePrefix + "test.001.001.01")
	for name, files := range map[string]map[string]string{
		"not xml":             {"a.xsd": "nope"},
		"foreign namespace":   {"a.xsd": schema("urn:example:other")},
		"duplicate namespace": {"a.xsd": iso, "b.xsd": iso},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, content := range files {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			good := schema(namespacePrefix + "good.001.001.01")
			if err := os.WriteFile(filepath.Join(dir, "good.xsd"), []byte(good), 0o600); err != nil {
				t.Fatal(err)
			}
			e, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			var loaded, rejected int
			for _, s := range e.Schemas() {
				if s.Error != "" {
					rejected++
				} else {
					loaded++
				}
			}
			if rejected != 1 || loaded != len(files) && loaded != 1 {
				t.Errorf("schemas = %+v", e.Schemas())
			}
		})
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing directory must fail")
	}
}

func TestIssuesAreCapped(t *testing.T) {
	e := loadTestEngine(t)
	body := strings.Repeat(`<Document xmlns="urn:x"/>`, maxIssues+5)
	result, err := e.Validate(context.Background(), []byte("<w>"+body+"</w>"))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != maxIssues || !result.Truncated || result.ISO20022Valid {
		t.Errorf("issues=%d truncated=%v valid=%v", len(result.Issues), result.Truncated, result.ISO20022Valid)
	}
}

func TestOnlyRejectedSchemas(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.xsd"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Validate(context.Background(), []byte("<a/>"))
	if !errors.Is(err, ErrNoSchemas) || !strings.Contains(err.Error(), "broken.xsd") {
		t.Errorf("err = %v", err)
	}
}

func TestMalformedReportsLine(t *testing.T) {
	result, err := loadTestEngine(t).Validate(context.Background(), []byte("<a>\n<b></a>"))
	if err != nil {
		t.Fatal(err)
	}
	if result.ISO20022Valid || result.EnvelopeChecked || result.Issues[0].Line != 2 {
		t.Errorf("result = %+v", result)
	}
}
