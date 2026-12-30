package schemasource

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/bundled"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
)

// Bundled adds the schemas shipped with the binary, except for message versions the
// catalog already has. A bundled schema that cannot be used is a build defect and fails.
func Bundled(catalog *app.Catalog) error {
	shipped, err := bundled.Schemas()
	if err != nil {
		return err
	}
	for _, s := range shipped {
		if catalog.Has(domain.NamespacePrefix + strings.TrimSuffix(s.File, ".xsd")) {
			continue
		}
		info := domain.SchemaInfo{File: s.File, Source: domain.SourceBundled, UpdatedAt: s.DownloadedAt}
		if err := add(catalog, bytes.NewReader(s.Data), info); err != nil {
			return fmt.Errorf("bundled schema %s: %w", s.File, err)
		}
	}
	return nil
}
