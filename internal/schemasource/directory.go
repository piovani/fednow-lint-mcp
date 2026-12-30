// Package schemasource fills a catalog with schemas: the user's directory and
// the ones shipped with the binary.
package schemasource

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/xsd"
)

// Directory adds every .xsd file of dir; an empty dir adds nothing. A file that cannot
// be used is recorded as rejected, so that one bad file does not take the others down.
func Directory(catalog *app.Catalog, dir string) error {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read schema directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".xsd") {
			continue
		}
		if err := addFile(catalog, filepath.Join(dir, entry.Name())); err != nil {
			catalog.Reject(domain.SchemaInfo{File: entry.Name(), Source: domain.SourceUser}, err)
		}
	}
	return nil
}

func addFile(catalog *app.Catalog, path string) error {
	// Stat before opening: opening a FIFO would block.
	stat, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return add(catalog, f, domain.SchemaInfo{
		File:      filepath.Base(path),
		Source:    domain.SourceUser,
		UpdatedAt: stat.ModTime().UTC().Format(time.RFC3339),
	})
}

// add compiles one schema and registers it.
func add(catalog *app.Catalog, r io.Reader, info domain.SchemaInfo) error {
	schema, err := xsd.Load(r)
	if err != nil {
		return err
	}
	return catalog.Add(schema, info)
}
