// Package app holds the use cases of the validator. It knows the domain and the
// XML engine, but not where schemas and messages come from.
package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
	"github.com/piovani/fednow-lint-mcp/internal/xsd"
)

// Schema checks a message element against one compiled schema.
type Schema interface {
	Namespace() string
	Validate(root *xmltree.Node) []xsd.Violation
}

type entry struct {
	schema Schema
	info   domain.SchemaInfo
}

// Catalog keeps the schemas by namespace, and remembers the files that were rejected.
// Fill it before use; after that it is safe for concurrent reads.
type Catalog struct {
	entries  map[string]entry
	rejected []domain.SchemaInfo
}

// NewCatalog returns an empty catalog.
func NewCatalog() *Catalog {
	return &Catalog{entries: map[string]entry{}}
}

// Add registers a schema. The message type and namespace of info are filled from it.
func (c *Catalog) Add(schema Schema, info domain.SchemaInfo) error {
	ns := schema.Namespace()
	if !domain.IsMessageNamespace(ns) {
		return fmt.Errorf("targetNamespace %q is not an ISO 20022 message namespace", ns)
	}
	if c.Has(ns) {
		return fmt.Errorf("a schema for %s is already loaded", ns)
	}
	info.Namespace, info.MessageType = ns, domain.MessageType(ns)
	c.entries[ns] = entry{schema, info}
	return nil
}

// Reject remembers a file that could not be used, and why.
func (c *Catalog) Reject(info domain.SchemaInfo, cause error) {
	info.Error = cause.Error()
	c.rejected = append(c.rejected, info)
}

// Has reports whether a schema for the namespace is loaded.
func (c *Catalog) Has(ns string) bool {
	_, ok := c.entries[ns]
	return ok
}

// List returns the loaded schemas ordered by message type, followed by the rejected files.
func (c *Catalog) List() []domain.SchemaInfo {
	list := make([]domain.SchemaInfo, 0, len(c.entries)+len(c.rejected))
	for _, e := range c.entries {
		list = append(list, e.info)
	}
	slices.SortFunc(list, func(a, b domain.SchemaInfo) int { return strings.Compare(a.MessageType, b.MessageType) })
	return append(list, c.rejected...)
}
