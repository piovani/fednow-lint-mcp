// Package validator is the entry point of the library: it wires the schema sources
// to the validation use case and re-exports the domain types callers need.
package validator

import (
	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/schemasource"
)

// Types of the domain and the use case, under their established names.
type (
	Engine     = app.Service
	Validator  = app.Validator
	Result     = domain.Result
	Issue      = domain.Issue
	SchemaInfo = domain.SchemaInfo
	SchemaUse  = domain.SchemaUse
)

// See the domain package.
const (
	Notice            = domain.Notice
	CodeMalformedXML  = domain.CodeMalformedXML
	CodeNoMessage     = domain.CodeNoMessage
	CodeUnknownSchema = domain.CodeUnknownSchema

	namespacePrefix = domain.NamespacePrefix
	maxIssues       = domain.MaxIssues
	sourceBundled   = domain.SourceBundled
	sourceUser      = domain.SourceUser
)

// ErrNoSchemas explains how to configure the validator when it has nothing to check against.
var ErrNoSchemas = domain.ErrNoSchemas

// Load reads every .xsd file in dir and nothing else. An empty dir string, or a directory
// without .xsd files, yields an engine without schemas.
func Load(dir string) (*Engine, error) {
	catalog := app.NewCatalog()
	if err := schemasource.Directory(catalog, dir); err != nil {
		return nil, err
	}
	return app.NewService(catalog), nil
}

// LoadWithBundled loads the schemas in dir, which may be empty, and then the ones shipped
// with the binary. A file in dir replaces the bundled schema for the same message version.
func LoadWithBundled(dir string) (*Engine, error) {
	catalog := app.NewCatalog()
	if err := schemasource.Directory(catalog, dir); err != nil {
		return nil, err
	}
	if err := schemasource.Bundled(catalog); err != nil {
		return nil, err
	}
	return app.NewService(catalog), nil
}
