//go:build unix

package schemasource

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/piovani/fednow-lint-mcp/internal/app"
)

func TestFIFOInSchemaDirectoryIsRejected(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe.xsd")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog := app.NewCatalog()
	done := make(chan error, 1)
	go func() { done <- Directory(catalog, dir) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		// Opening for writing releases the blocked reader.
		if w, err := os.OpenFile(pipe, os.O_WRONLY, 0); err == nil {
			_ = w.Close()
		}
		t.Fatal("loading blocked on the FIFO")
	}
	list := catalog.List()
	if len(list) != 1 || !strings.Contains(list[0].Error, "not a regular file") {
		t.Errorf("list = %+v", list)
	}
}
