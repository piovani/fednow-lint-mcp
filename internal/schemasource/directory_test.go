package schemasource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
)

const userSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
	`targetNamespace="urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08" elementFormDefault="qualified">` +
	`<xs:element name="Document" type="xs:string"/></xs:schema>`

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryLoadsAndRejects(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "MINE.XSD"), userSchema)
	write(t, filepath.Join(dir, "broken.xsd"), "nope")
	write(t, filepath.Join(dir, "notes.txt"), "nope")
	if err := os.Mkdir(filepath.Join(dir, "sub.xsd"), 0o700); err != nil {
		t.Fatal(err)
	}
	modified := time.Date(2026, 3, 4, 5, 6, 7, 0, time.FixedZone("x", -3*3600))
	if err := os.Chtimes(filepath.Join(dir, "MINE.XSD"), modified, modified); err != nil {
		t.Fatal(err)
	}

	catalog := app.NewCatalog()
	if err := Directory(catalog, dir); err != nil {
		t.Fatal(err)
	}
	list := catalog.List()
	if len(list) != 2 {
		t.Fatalf("list = %+v", list)
	}
	if list[0].File != "MINE.XSD" || list[0].Source != domain.SourceUser || list[0].UpdatedAt != "2026-03-04T08:06:07Z" {
		t.Errorf("loaded = %+v", list[0])
	}
	if list[1].File != "broken.xsd" || list[1].Error == "" {
		t.Errorf("rejected = %+v", list[1])
	}
}

func TestDirectoryThatCannotBeReadIsAnError(t *testing.T) {
	err := Directory(app.NewCatalog(), filepath.Join(t.TempDir(), "none"))
	if err == nil || !strings.Contains(err.Error(), "read schema directory") {
		t.Errorf("err = %v", err)
	}
}

func TestBundledDoesNotReplaceUserSchema(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "mine.xsd"), userSchema)
	catalog := app.NewCatalog()
	if err := Directory(catalog, dir); err != nil {
		t.Fatal(err)
	}
	if err := Bundled(catalog); err != nil {
		t.Fatal(err)
	}
	for _, s := range catalog.List() {
		if s.MessageType == "pacs.008.001.08" && s.Source != domain.SourceUser {
			t.Errorf("bundled schema replaced the user one: %+v", s)
		}
	}
}
