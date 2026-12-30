package xsd

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"

	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

const (
	xsdNS = "http://www.w3.org/2001/XMLSchema"
	xmlNS = "http://www.w3.org/XML/1998/namespace"
)

// Schema is a compiled, immutable schema.
type Schema struct {
	namespace string
	elements  map[string]elemType
	rootNames []string // global elements in schema order
}

// Namespace is the schema's targetNamespace.
func (s *Schema) Namespace() string { return s.namespace }

// elemType holds exactly one of the two.
type elemType struct {
	simple  *simpleType
	complex *complexType
}

// complexType has either a content model or a simple value.
type complexType struct {
	model  *model
	simple *simpleType
	attrs  []attribute
}

type attribute struct {
	name     string
	typ      *simpleType
	required bool
}

// Load reads and compiles a schema. Anything outside the supported subset is an
// error.
func Load(r io.Reader) (*Schema, error) {
	data, err := io.ReadAll(io.LimitReader(r, xmltree.MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	root, err := xmltree.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse schema: %w", err)
	}
	s, err := compile(root)
	if err != nil {
		return nil, fmt.Errorf("load schema: %w", err)
	}
	return s, nil
}

type loader struct {
	s            *Schema
	simpleDecls  map[string]element
	complexDecls map[string]element
	simple       map[string]*simpleType // nil value while being compiled
	complex      map[string]*complexType
}

func compile(n *xmltree.Node) (*Schema, error) {
	root, target, err := schemaRoot(n)
	if err != nil {
		return nil, err
	}
	l := newLoader(target)
	// Declare every type before compiling any, since references go forwards.
	elements, typeNames, err := l.declare(root)
	if err != nil {
		return nil, err
	}
	if err := l.compileTypes(typeNames); err != nil {
		return nil, err
	}
	if err := l.addElements(elements); err != nil {
		return nil, err
	}
	if len(elements) == 0 {
		return nil, root.errorf("no global element")
	}
	return l.s, nil
}

// schemaRoot checks the <schema> element and returns it with its target namespace.
func schemaRoot(n *xmltree.Node) (element, string, error) {
	if n.Name != (xml.Name{Space: xsdNS, Local: "schema"}) {
		return element{}, "", errors.New("root element is not an XML Schema <schema>")
	}
	root := inScope(n, map[string]string{"xml": xmlNS})
	a, err := root.attrs("targetNamespace", "elementFormDefault", "attributeFormDefault", "version")
	if err != nil {
		return element{}, "", err
	}
	switch {
	case a["targetNamespace"] == "":
		return element{}, "", root.errorf("missing targetNamespace")
	case a["elementFormDefault"] != "qualified":
		return element{}, "", root.errorf("elementFormDefault must be qualified")
	case a["attributeFormDefault"] != "" && a["attributeFormDefault"] != "unqualified":
		return element{}, "", root.errorf("attributeFormDefault must be unqualified")
	}
	return root, a["targetNamespace"], nil
}

func newLoader(target string) *loader {
	return &loader{
		s:            &Schema{namespace: target, elements: map[string]elemType{}},
		simpleDecls:  map[string]element{},
		complexDecls: map[string]element{},
		simple:       map[string]*simpleType{},
		complex:      map[string]*complexType{},
	}
}

// declare registers the named types and returns the global elements and type
// names in schema order.
func (l *loader) declare(root element) (elements []element, typeNames []string, err error) {
	tops, err := root.children()
	if err != nil {
		return nil, nil, err
	}
	for _, c := range tops {
		switch c.Name.Local {
		case "element":
			elements = append(elements, c)
		case "simpleType", "complexType":
			name, err := l.declareType(c)
			if err != nil {
				return nil, nil, err
			}
			typeNames = append(typeNames, name)
		default:
			return nil, nil, root.unsupported(c)
		}
	}
	return elements, typeNames, nil
}

func (l *loader) declareType(c element) (string, error) {
	a, err := c.attrs("name")
	if err != nil {
		return "", err
	}
	name := a["name"]
	if err := checkName(c, name); err != nil {
		return "", err
	}
	_, isSimple := l.simpleDecls[name]
	_, isComplex := l.complexDecls[name]
	if isSimple || isComplex {
		return "", c.errorf("duplicate type %s", name)
	}
	if c.Name.Local == "simpleType" {
		l.simpleDecls[name] = c
	} else {
		l.complexDecls[name] = c
		l.complex[name] = &complexType{}
	}
	return name, nil
}

func (l *loader) compileTypes(names []string) error {
	for _, name := range names {
		var err error
		if e, ok := l.simpleDecls[name]; ok {
			_, err = l.simpleByName(e, name)
		} else {
			err = l.complexInto(l.complexDecls[name], l.complex[name])
		}
		if err != nil {
			return fmt.Errorf("type %s: %w", name, err)
		}
	}
	return nil
}

func (l *loader) addElements(elements []element) error {
	for _, e := range elements {
		name, typ, err := l.elementDecl(e, "name", "type")
		if err != nil {
			return err
		}
		if _, dup := l.s.elements[name]; dup {
			return e.errorf("duplicate element %s", name)
		}
		l.s.elements[name] = typ
		l.s.rootNames = append(l.s.rootNames, name)
	}
	return nil
}
