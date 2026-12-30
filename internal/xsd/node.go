package xsd

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

// element is a schema node with the namespace prefixes in scope on it.
type element struct {
	*xmltree.Node
	scope map[string]string
}

func inScope(n *xmltree.Node, parent map[string]string) element {
	scope, copied := parent, false
	for _, a := range n.Attr {
		prefix := a.Name.Local
		if a.Name.Space != "xmlns" {
			if a.Name.Space != "" || a.Name.Local != "xmlns" {
				continue
			}
			prefix = ""
		}
		if !copied {
			scope, copied = maps.Clone(parent), true
		}
		scope[prefix] = a.Value
	}
	return element{n, scope}
}

func (e element) errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: <%s>: %w", e.Line, e.Name.Local, fmt.Errorf(format, args...))
}

// attrs returns the unqualified attributes, rejecting any not listed.
func (e element) attrs(allowed ...string) (map[string]string, error) {
	out := map[string]string{}
	for _, a := range e.Attr {
		switch {
		case a.Name.Space == "xmlns", a.Name.Space == "" && a.Name.Local == "xmlns":
		case a.Name.Space == xsiNS && a.Name.Local == "schemaLocation", a.Name.Space == xmlNS && a.Name.Local == "lang":
		case a.Name.Space == "" && (a.Name.Local == "id" || slices.Contains(allowed, a.Name.Local)):
			out[a.Name.Local] = a.Value
		default:
			return nil, e.errorf("unsupported attribute %s", a.Name.Local)
		}
	}
	return out, nil
}

// children returns the child constructs without annotations.
func (e element) children() ([]element, error) {
	if strings.TrimFunc(e.Text, isSpace) != "" {
		return nil, e.errorf("unexpected text")
	}
	var out []element
	for _, c := range e.Children {
		if c.Name.Space != xsdNS {
			return nil, e.errorf("unsupported element %s from another namespace", c.Name.Local)
		}
		if c.Name.Local != "annotation" {
			out = append(out, inScope(c, e.scope))
		}
	}
	return out, nil
}

func (e element) unsupported(c element) error {
	return c.errorf("unsupported construct %s inside %s", c.Name.Local, e.Name.Local)
}

// empty rejects any child construct.
func (e element) empty() error {
	kids, err := e.children()
	if err != nil {
		return err
	}
	if len(kids) > 0 {
		return e.unsupported(kids[0])
	}
	return nil
}

// only returns the single child with one of the given names.
func (e element) only(names ...string) (element, error) {
	kids, err := e.children()
	if err != nil {
		return element{}, err
	}
	for _, c := range kids {
		if !slices.Contains(names, c.Name.Local) {
			return element{}, e.unsupported(c)
		}
	}
	if len(kids) != 1 {
		return element{}, e.errorf("expected exactly one %s", strings.Join(names, " or "))
	}
	return kids[0], nil
}

func checkName(e element, name string) error {
	for i, r := range name {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || r != '-' && r != '.' && !unicode.IsDigit(r) && !unicode.IsMark(r)) {
			return e.errorf("invalid name %q", name)
		}
	}
	if name == "" {
		return e.errorf("missing name")
	}
	return nil
}
