package validator

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBundledSchemasAllLoad(t *testing.T) {
	e, err := LoadWithBundled("")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Schemas()) < 25 {
		t.Fatalf("schemas = %d", len(e.Schemas()))
	}
	for _, s := range e.Schemas() {
		if s.Error != "" || s.Source != sourceBundled || s.UpdatedAt == "" {
			t.Errorf("schema = %+v", s)
		}
	}
	result, err := e.Validate(context.Background(),
		[]byte(`<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08"/>`))
	if err != nil {
		t.Fatal(err)
	}
	if result.ISO20022Valid || result.SchemasUpdatedAt == "" {
		t.Errorf("result = %+v", result)
	}
}

func TestUserSchemaReplacesBundled(t *testing.T) {
	e, err := LoadWithBundled(filepath.Join(testdata, "schemas"))
	if err != nil {
		t.Fatal(err)
	}
	users := 0
	for _, s := range e.Schemas() {
		if s.Error != "" {
			t.Errorf("rejected: %+v", s)
		}
		if s.Source == sourceUser {
			users++
		}
	}
	if users != 4 {
		t.Errorf("user schemas = %d, want 4", users)
	}
}
