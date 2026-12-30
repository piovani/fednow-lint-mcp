package bundled

import (
	"io/fs"
	"testing"
	"time"
)

func TestManifestCoversEveryFile(t *testing.T) {
	schemas, err := Schemas()
	if err != nil {
		t.Fatal(err)
	}
	onDisk, err := fs.Glob(files, "xsd/*.xsd")
	if err != nil {
		t.Fatal(err)
	}
	if len(schemas) != len(onDisk) || len(schemas) == 0 {
		t.Fatalf("manifest lists %d files, %d embedded", len(schemas), len(onDisk))
	}
	for _, s := range schemas {
		if _, err := time.Parse(time.RFC3339, s.DownloadedAt); err != nil {
			t.Errorf("%s: %v", s.File, err)
		}
	}
}
