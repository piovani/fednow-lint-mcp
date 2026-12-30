package xmltree

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits applied to every parsed document.
const (
	MaxBytes = 2 << 20
	MaxDepth = 64
)

const (
	xmlURI   = "http://www.w3.org/XML/1998/namespace"
	xmlnsURI = "http://www.w3.org/2000/xmlns/"
)

// Node is one element of a parsed document.
//
// Name and Attr names carry the resolved namespace URI in Space. Namespace
// declarations are kept in Attr as {"", "xmlns"} or {"xmlns", prefix}, so that
// callers can resolve qualified names found in attribute values.
// Text is all character data directly inside the element, whitespace included.
type Node struct {
	Name     xml.Name
	Attr     []xml.Attr
	Children []*Node
	Text     string
	Line     int
}

// Error reports why a document was rejected. Msg never quotes the document.
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

type frame struct {
	node     *Node
	raw      xml.Name // prefix and local name, for end tag matching
	declared []string // prefixes declared here
	text     strings.Builder
}

type parser struct {
	ns    map[string][]string // prefix -> stack of bound URIs
	stack []*frame
	root  *Node
	line  int
}

func (p *parser) fail(msg string) error { return &Error{Line: p.line, Msg: msg} }

// Parse reads one XML document. It rejects directives (including DOCTYPE),
// input over MaxBytes, nesting over MaxDepth and namespace errors. Only UTF-8
// XML 1.0 is accepted. The returned error is always an *Error.
func Parse(data []byte) (*Node, error) {
	p := &parser{ns: map[string][]string{"xml": {xmlURI}}, line: 1}
	data, err := p.prepare(data)
	if err != nil {
		return nil, err
	}
	if err := p.readTokens(data); err != nil {
		return nil, err
	}
	return p.finish()
}

// prepare applies the limits on the raw input and drops a byte order mark.
func (p *parser) prepare(data []byte) ([]byte, error) {
	if len(data) > MaxBytes {
		return nil, p.fail("document is too large")
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if !utf8.Valid(data) {
		return nil, p.fail("document is not valid UTF-8")
	}
	if err := p.checkChars(data); err != nil {
		return nil, err
	}
	p.line = 1
	return data, nil
}

func (p *parser) readTokens(data []byte) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		p.line, _ = d.InputPos()
		start := d.InputOffset()
		// RawToken: Token silently keeps undeclared prefixes as namespaces.
		tok, err := d.RawToken()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			// The decoder's message can quote the document, so drop it.
			p.line, _ = d.InputPos()
			return p.fail("malformed XML")
		}
		if err := p.handle(tok, data[start:d.InputOffset()], start == 0); err != nil {
			return err
		}
	}
}

// handle adds one token to the tree. raw is its source text.
func (p *parser) handle(tok xml.Token, raw []byte, first bool) error {
	switch t := tok.(type) {
	case xml.StartElement:
		if err := p.checkTag(raw); err != nil {
			return err
		}
		return p.start(t)
	case xml.EndElement:
		return p.end(t)
	case xml.CharData:
		return p.text(t, raw)
	case xml.Directive:
		return p.fail("DOCTYPE and other directives are not allowed")
	case xml.ProcInst:
		return p.checkInstruction(t.Target, raw, first)
	}
	return nil
}

func (p *parser) text(t xml.CharData, raw []byte) error {
	if len(p.stack) > 0 {
		// In a CDATA section "&#" is plain text, not a reference.
		if !bytes.HasPrefix(raw, []byte("<![CDATA[")) {
			if err := p.checkReferences(raw); err != nil {
				return err
			}
		}
		p.stack[len(p.stack)-1].text.Write(t)
		return nil
	}
	if len(bytes.Trim(raw, " \t\r\n")) > 0 {
		return p.fail("content outside the root element")
	}
	return nil
}

// finish returns the tree once every element has been closed.
func (p *parser) finish() (*Node, error) {
	if len(p.stack) > 0 {
		return nil, p.fail("unexpected end of document")
	}
	if p.root == nil {
		return nil, p.fail("document has no root element")
	}
	return p.root, nil
}

func validLocal(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return (r == '_' || unicode.IsLetter(r)) && !strings.Contains(s, ":")
}

func (p *parser) lookup(prefix string) (string, bool) {
	s := p.ns[prefix]
	if len(s) == 0 {
		return "", prefix == ""
	}
	return s[len(s)-1], true
}

func (p *parser) resolve(n xml.Name) (xml.Name, error) {
	if !validLocal(n.Local) {
		return n, p.fail("invalid name")
	}
	uri, ok := p.lookup(n.Space)
	if !ok {
		return n, p.fail("undeclared namespace prefix")
	}
	return xml.Name{Space: uri, Local: n.Local}, nil
}

func (p *parser) declare(f *frame, prefix, uri string) error {
	switch {
	case prefix == "xmlns" || uri == xmlnsURI || uri == "xmlns":
		return p.fail("reserved namespace declaration")
	case (prefix == "xml") != (uri == xmlURI):
		return p.fail("reserved namespace declaration")
	case prefix != "" && uri == "":
		return p.fail("empty namespace for a prefix")
	}
	p.ns[prefix] = append(p.ns[prefix], uri)
	f.declared = append(f.declared, prefix)
	return nil
}

func (p *parser) start(t xml.StartElement) error {
	if len(p.stack) == 0 && p.root != nil {
		return p.fail("more than one root element")
	}
	if len(p.stack) >= MaxDepth {
		return p.fail("elements are nested too deeply")
	}
	f := &frame{node: &Node{Line: p.line}, raw: t.Name}
	seen := make(map[xml.Name]bool, len(t.Attr))
	// Declarations apply to the whole tag, so bind them first.
	if err := p.bindNamespaces(f, t.Attr, seen); err != nil {
		return err
	}
	if t.Name.Space == "xmlns" {
		return p.fail("reserved namespace prefix")
	}
	name, err := p.resolve(t.Name)
	if err != nil {
		return err
	}
	f.node.Name = name
	if err := p.resolveAttributes(t.Attr, seen); err != nil {
		return err
	}
	if len(t.Attr) > 0 {
		f.node.Attr = t.Attr
	}
	p.push(f)
	return nil
}

func isDeclaration(n xml.Name) bool {
	return n.Space == "xmlns" || (n.Space == "" && n.Local == "xmlns")
}

func (p *parser) bindNamespaces(f *frame, attrs []xml.Attr, seen map[xml.Name]bool) error {
	for _, a := range attrs {
		if !isDeclaration(a.Name) {
			continue
		}
		var prefix string
		if a.Name.Space == "xmlns" {
			if !validLocal(a.Name.Local) {
				return p.fail("invalid name")
			}
			prefix = a.Name.Local
		}
		if seen[a.Name] {
			return p.fail("duplicate attribute")
		}
		seen[a.Name] = true
		if err := p.declare(f, prefix, a.Value); err != nil {
			return err
		}
	}
	return nil
}

// resolveAttributes replaces prefixes by namespaces in the names of attrs.
func (p *parser) resolveAttributes(attrs []xml.Attr, seen map[xml.Name]bool) error {
	for i, a := range attrs {
		if isDeclaration(a.Name) {
			continue
		}
		var err error
		if a.Name.Space == "" {
			if !validLocal(a.Name.Local) {
				return p.fail("invalid name")
			}
		} else if a.Name, err = p.resolve(a.Name); err != nil {
			return err
		}
		if seen[a.Name] {
			return p.fail("duplicate attribute")
		}
		seen[a.Name] = true
		attrs[i] = a
	}
	return nil
}

// push attaches the element to its parent and makes it the current one.
func (p *parser) push(f *frame) {
	if len(p.stack) == 0 {
		p.root = f.node
	} else {
		parent := p.stack[len(p.stack)-1].node
		parent.Children = append(parent.Children, f.node)
	}
	p.stack = append(p.stack, f)
}

func (p *parser) end(t xml.EndElement) error {
	if len(p.stack) == 0 {
		return p.fail("unexpected end tag")
	}
	f := p.stack[len(p.stack)-1]
	if f.raw != t.Name {
		return p.fail("end tag does not match start tag")
	}
	f.node.Text = f.text.String()
	for _, prefix := range f.declared {
		p.ns[prefix] = p.ns[prefix][:len(p.ns[prefix])-1]
	}
	p.stack = p.stack[:len(p.stack)-1]
	return nil
}
