package validator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/piovani/fednow-lint-mcp/internal/bundled"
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

const (
	sourceBundled = "bundled"
	sourceUser    = "user"
)

// Load reads every .xsd file in dir and nothing else. An empty dir string, or a directory
// without .xsd files, yields an engine without schemas. A file that cannot be used is reported
// by Schemas with its error, so that one bad file does not take the others down.
func Load(dir string) (*Engine, error) {
	e := newEngine()
	if err := e.addDir(dir); err != nil {
		return nil, err
	}
	e.sort()
	return e, nil
}

// LoadWithBundled loads the schemas shipped with the binary, after those in dir, which may be
// empty. A file in dir replaces the bundled schema for the same message version.
func LoadWithBundled(dir string) (*Engine, error) {
	e := newEngine()
	if err := e.addDir(dir); err != nil {
		return nil, err
	}
	shipped, err := bundled.Schemas()
	if err != nil {
		return nil, err
	}
	for _, s := range shipped {
		if _, ok := e.schemas[namespacePrefix+strings.TrimSuffix(s.File, ".xsd")]; ok {
			continue
		}
		info := SchemaInfo{File: s.File, Source: sourceBundled, UpdatedAt: s.DownloadedAt}
		if err := e.add(bytes.NewReader(s.Data), info); err != nil {
			return nil, fmt.Errorf("bundled schema %s: %w", s.File, err)
		}
	}
	e.sort()
	return e, nil
}

func newEngine() *Engine {
	return &Engine{schemas: map[string]*xsd.Schema{}, infos: []SchemaInfo{}}
}

func (e *Engine) sort() {
	slices.SortFunc(e.infos, func(a, b SchemaInfo) int { return strings.Compare(a.MessageType, b.MessageType) })
}

func (e *Engine) addDir(dir string) error {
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
		if err := e.addFile(filepath.Join(dir, entry.Name())); err != nil {
			e.rejected = append(e.rejected, SchemaInfo{File: entry.Name(), Source: sourceUser, Error: err.Error()})
		}
	}
	return nil
}

func (e *Engine) addFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	info := SchemaInfo{File: filepath.Base(path), Source: sourceUser, UpdatedAt: stat.ModTime().UTC().Format(time.RFC3339)}
	return e.add(f, info)
}

func (e *Engine) add(r io.Reader, info SchemaInfo) error {
	schema, err := xsd.Load(r)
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
	info.MessageType = strings.TrimPrefix(ns, namespacePrefix)
	info.Namespace = ns
	e.infos = append(e.infos, info)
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
	result := Result{
		MessageTypes: []string{}, Issues: []Issue{}, EnvelopeChecked: true, Notice: Notice,
		SchemasUsed: []SchemaUse{}, SchemaWarnings: []string{},
	}
	for _, r := range e.rejected {
		result.SchemaWarnings = append(result.SchemaWarnings, r.File+" was NOT applied: "+r.Error)
	}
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
	messageType := strings.TrimPrefix(ns, namespacePrefix)
	result.MessageTypes = append(result.MessageTypes, messageType)
	for _, info := range e.infos {
		// RFC 3339 timestamps in UTC order as strings.
		if info.MessageType != messageType {
			continue
		}
		result.SchemasUsed = append(result.SchemasUsed, SchemaUse{MessageType: messageType, Source: info.Source})
		if info.UpdatedAt > result.SchemasUpdatedAt {
			result.SchemasUpdatedAt = info.UpdatedAt
		}
	}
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
