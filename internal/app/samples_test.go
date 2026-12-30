package app_test

import (
	"os"
	"path/filepath"
	"testing"
)

// The samples are what people try first, so they must pass with the schemas in the binary.
func TestValidSamplesPassWithBundledSchemas(t *testing.T) {
	files, err := filepath.Glob("../../testdata/cases/valid/*.xml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no samples: %v", err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if result := validate(t, string(data)); !result.ISO20022Valid {
			t.Errorf("%s: %+v", path, result.Issues)
		}
	}
}
