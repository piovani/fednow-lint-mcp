package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

// Validator is what the MCP server and CLI depend on.
type Validator interface {
	Validate(ctx context.Context, xml []byte) (domain.Result, error)
	Schemas() []domain.SchemaInfo
}

// Service validates messages against the schemas of a catalog. It is safe for concurrent use.
type Service struct {
	catalog *Catalog
}

var _ Validator = (*Service)(nil)

// NewService returns a validator over an already filled catalog.
func NewService(catalog *Catalog) *Service {
	return &Service{catalog: catalog}
}

// Schemas lists the loaded schemas, followed by the rejected files.
func (s *Service) Schemas() []domain.SchemaInfo { return s.catalog.List() }

// Validate checks every AppHdr and Document found in data. Problems in the message are
// reported as issues; an error means validation could not run.
func (s *Service) Validate(ctx context.Context, data []byte) (domain.Result, error) {
	if err := ctx.Err(); err != nil {
		return domain.Result{}, err
	}
	if len(s.catalog.entries) == 0 {
		return domain.Result{}, s.noSchemasError()
	}

	result := domain.NewResult()
	for _, rejected := range s.catalog.rejected {
		result.WarnRejected(rejected)
	}

	root, err := xmltree.Parse(data)
	if err != nil {
		return unreadable(result, malformed(err)), nil
	}
	messages := findMessages(root, nil, nil)
	if len(messages) == 0 {
		return unreadable(result, domain.Issue{Code: domain.CodeNoMessage, Message: "no AppHdr or Document element found"}), nil
	}
	for _, m := range messages {
		if err := ctx.Err(); err != nil {
			return domain.Result{}, err
		}
		if m.node != root {
			result.EnvelopeChecked = false
		}
		s.check(&result, m)
	}
	result.ISO20022Valid = len(result.Issues) == 0
	return result, nil
}

// check validates one message against the schema of its namespace.
func (s *Service) check(result *domain.Result, m message) {
	ns := m.node.Name.Space
	found, ok := s.catalog.entries[ns]
	if !ok {
		if !result.Full() {
			result.AddIssue(s.unknownSchema(m))
		}
		return
	}
	result.AddMessage(found.info)
	for _, v := range found.schema.Validate(m.node) {
		if result.Full() {
			return
		}
		result.AddIssue(domain.Issue{Code: v.Code, Path: m.wrapper.path() + v.Path, Line: v.Line, Message: v.Message})
	}
}

func (s *Service) unknownSchema(m message) domain.Issue {
	ns := m.node.Name.Space
	detail := "the element namespace is not an ISO 20022 message namespace"
	if domain.IsMessageNamespace(ns) {
		detail = "no schema is loaded for " + domain.MessageType(ns)
		if n := len(s.catalog.rejected); n > 0 {
			detail += fmt.Sprintf(" (%d .xsd file(s) failed to load; see list_schemas)", n)
		}
	}
	return domain.Issue{Code: domain.CodeUnknownSchema, Path: m.path(), Line: m.node.Line, Message: detail}
}

func (s *Service) noSchemasError() error {
	rejected := s.catalog.rejected
	if len(rejected) == 0 {
		return domain.ErrNoSchemas
	}
	return fmt.Errorf("%w (%d .xsd file(s) failed to load, first: %s: %s)",
		domain.ErrNoSchemas, len(rejected), rejected[0].File, rejected[0].Error)
}

// unreadable finishes a result for input in which no message could be checked.
func unreadable(result domain.Result, issue domain.Issue) domain.Result {
	result.EnvelopeChecked = false
	result.AddIssue(issue)
	return result
}

func malformed(err error) domain.Issue {
	issue := domain.Issue{Code: domain.CodeMalformedXML, Message: err.Error()}
	var parseErr *xmltree.Error
	if errors.As(err, &parseErr) {
		issue.Line, issue.Message = parseErr.Line, parseErr.Msg
	}
	return issue
}
