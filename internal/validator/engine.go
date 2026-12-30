package validator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
	"github.com/piovani/fednow-lint-mcp/internal/xsd"
)

const (
	namespacePrefix = "urn:iso:std:iso:20022:tech:xsd:"
	maxIssues       = 100
)

// ErrNoSchemas explains how to configure the validator when it has nothing to check against.
var ErrNoSchemas = errors.New("no XSD schemas are loaded: download the ISO 20022 schemas for your message versions " +
	"(from iso20022.org or Swift MyStandards), put the .xsd files in one directory and start the server with " +
	"--schemas DIR or FEDNOW_LINT_SCHEMAS=DIR")

var messageNamespace = regexp.MustCompile(`^urn:iso:std:iso:20022:tech:xsd:[a-z]{4}\.\d{3}\.\d{3}\.\d{2}$`)

// Engine validates messages against the schemas loaded from a directory. It is safe for concurrent use.
type Engine struct {
	schemas  map[string]*xsd.Schema
	infos    []SchemaInfo
	rejected []SchemaInfo
}

var _ Validator = (*Engine)(nil)

// Load reads every .xsd file in dir. A file that cannot be used is reported by Schemas
// with its error, so that one bad file does not take the others down. An empty dir string, or a directory without .xsd files,
// yields an engine without schemas.
func Load(dir string) (*Engine, error) {
	e := &Engine{schemas: map[string]*xsd.Schema{}, infos: []SchemaInfo{}}
	if dir == "" {
		return e, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read schema directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".xsd") {
			continue
		}
		if err := e.add(filepath.Join(dir, entry.Name())); err != nil {
			e.rejected = append(e.rejected, SchemaInfo{File: entry.Name(), Error: err.Error()})
		}
	}
	slices.SortFunc(e.infos, func(a, b SchemaInfo) int { return strings.Compare(a.MessageType, b.MessageType) })
	return e, nil
}

func (e *Engine) add(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	schema, err := xsd.Load(f)
	if err != nil {
		return err
	}
	ns := schema.Namespace()
	if !messageNamespace.MatchString(ns) {
		return fmt.Errorf("targetNamespace %q is not an ISO 20022 message namespace", ns)
	}
	if _, ok := e.schemas[ns]; ok {
		return fmt.Errorf("a schema for %s is already loaded", ns)
	}
	e.schemas[ns] = schema
	e.infos = append(e.infos, SchemaInfo{
		MessageType: strings.TrimPrefix(ns, namespacePrefix),
		Namespace:   ns,
		File:        filepath.Base(path),
	})
	return nil
}

// Schemas lists the loaded schemas ordered by message type, followed by the rejected files.
func (e *Engine) Schemas() []SchemaInfo { return append(slices.Clone(e.infos), e.rejected...) }

// Validate checks every AppHdr and Document found in data. Problems in the message are
// reported as issues; an error means validation could not run.
func (e *Engine) Validate(ctx context.Context, data []byte) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if len(e.schemas) == 0 {
		if len(e.rejected) > 0 {
			return Result{}, fmt.Errorf("%w (%d .xsd file(s) failed to load, first: %s: %s)",
				ErrNoSchemas, len(e.rejected), e.rejected[0].File, e.rejected[0].Error)
		}
		return Result{}, ErrNoSchemas
	}
	result := Result{MessageTypes: []string{}, Issues: []Issue{}, EnvelopeChecked: true, Notice: Notice}
	root, err := xmltree.Parse(data)
	if err != nil {
		result.EnvelopeChecked = false
		issue := Issue{Code: CodeMalformedXML, Message: err.Error()}
		var parseErr *xmltree.Error
		if errors.As(err, &parseErr) {
			issue.Line = parseErr.Line
		}
		result.add(issue)
		return result, nil
	}
	found := findMessages(root, "", nil)
	if len(found) == 0 {
		result.EnvelopeChecked = false
		result.add(Issue{Code: CodeNoMessage, Message: "no AppHdr or Document element found"})
		return result, nil
	}
	for _, m := range found {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if m.node != root {
			result.EnvelopeChecked = false
		}
		e.check(&result, m)
	}
	result.ISO20022Valid = len(result.Issues) == 0
	return result, nil
}

func (e *Engine) check(result *Result, m located) {
	ns := m.node.Name.Space
	path := m.parent + "/" + m.node.Name.Local
	schema, ok := e.schemas[ns]
	if !ok {
		detail := "the element namespace is not an ISO 20022 message namespace"
		if messageNamespace.MatchString(ns) {
			detail = "no schema is loaded for " + strings.TrimPrefix(ns, namespacePrefix)
			if len(e.rejected) > 0 {
				detail += fmt.Sprintf(" (%d .xsd file(s) failed to load; see list_schemas)", len(e.rejected))
			}
		}
		result.add(Issue{Code: CodeUnknownSchema, Path: path, Line: m.node.Line, Message: detail})
		return
	}
	result.MessageTypes = append(result.MessageTypes, strings.TrimPrefix(ns, namespacePrefix))
	for _, v := range schema.Validate(m.node) {
		result.add(Issue{Code: v.Code, Path: m.parent + v.Path, Line: v.Line, Message: v.Message})
	}
}

func (r *Result) add(issue Issue) {
	if len(r.Issues) >= maxIssues {
		r.Truncated = true
		return
	}
	r.Issues = append(r.Issues, issue)
}

type located struct {
	node   *xmltree.Node
	parent string
}

// findMessages returns the outermost AppHdr and Document elements.
func findMessages(n *xmltree.Node, parent string, found []located) []located {
	if n.Name.Local == "AppHdr" || n.Name.Local == "Document" {
		return append(found, located{n, parent})
	}
	for _, child := range n.Children {
		found = findMessages(child, parent+"/"+n.Name.Local, found)
	}
	return found
}
