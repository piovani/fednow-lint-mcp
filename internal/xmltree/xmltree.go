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
	if len(data) > MaxBytes {
		return nil, p.fail("document is too large")
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if !utf8.Valid(data) {
		return nil, p.fail("document is not valid UTF-8")
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		p.line, _ = d.InputPos()
		start := d.InputOffset()
		// RawToken: Token silently keeps undeclared prefixes as namespaces.
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			// The decoder's message can quote the document, so drop it.
			p.line, _ = d.InputPos()
			return nil, p.fail("malformed XML")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			err = p.start(t)
		case xml.EndElement:
			err = p.end(t)
		case xml.CharData:
			if len(p.stack) > 0 {
				p.stack[len(p.stack)-1].text.Write(t)
			} else if len(bytes.Trim(data[start:d.InputOffset()], " \t\r\n")) > 0 {
				err = p.fail("content outside the root element")
			}
		case xml.Directive:
			err = p.fail("DOCTYPE and other directives are not allowed")
		case xml.ProcInst:
			if strings.EqualFold(t.Target, "xml") && (start != 0 || t.Target != "xml") {
				err = p.fail("XML declaration is only allowed at the start")
			}
		}
		if err != nil {
			return nil, err
		}
	}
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
	// Declarations apply to the whole tag, so bind them first.
	seen := make(map[xml.Name]bool, len(t.Attr))
	for _, a := range t.Attr {
		var prefix string
		switch {
		case a.Name.Space == "xmlns":
			if !validLocal(a.Name.Local) {
				return p.fail("invalid name")
			}
			prefix = a.Name.Local
		case a.Name.Space == "" && a.Name.Local == "xmlns":
		default:
			continue
		}
		if seen[a.Name] {
			return p.fail("duplicate attribute")
		}
		seen[a.Name] = true
		if err := p.declare(f, prefix, a.Value); err != nil {
			return err
		}
	}
	if t.Name.Space == "xmlns" {
		return p.fail("reserved namespace prefix")
	}
	name, err := p.resolve(t.Name)
	if err != nil {
		return err
	}
	f.node.Name = name
	for i, a := range t.Attr {
		if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
			continue
		}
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
		t.Attr[i] = a
	}
	if len(t.Attr) > 0 {
		f.node.Attr = t.Attr
	}
	if len(p.stack) == 0 {
		p.root = f.node
	} else {
		parent := p.stack[len(p.stack)-1].node
		parent.Children = append(parent.Children, f.node)
	}
	p.stack = append(p.stack, f)
	return nil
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
