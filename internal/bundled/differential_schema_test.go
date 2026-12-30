package bundled_test

// A deliberately separate reading of the XSDs, built on encoding/xml, so that
// the differential test does not share the engine's own parsing mistakes. It
// knows only what the bundled schemas use and fails on anything else.

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const unboundedOccurs = -1

type genSimple struct {
	name     string
	prim     string
	patterns []string // of the most derived step that has any
	enum     []string
	minLen   int // -1 when unset
	maxLen   int
	total    int
	fraction int
	minInc   string
}

type genAttr struct {
	name     string
	typ      *genSimple
	required bool
}

type genComplex struct {
	name    string
	root    *particle  // element content
	content *genSimple // simple content
	attrs   []genAttr
}

type particle struct {
	kind     string // element, any, sequence, choice
	min, max int
	name     string
	typeName string
	wildNS   string
	kids     []*particle
}

type genSchema struct {
	ns       string
	root     string // name of the global element
	rootType string
	simple   map[string]*genSimple
	complex  map[string]*genComplex
}

type rawNode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Kids    []rawNode  `xml:",any"`
}

func (n rawNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Space == "" && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n rawNode) children() []rawNode {
	var out []rawNode
	for _, k := range n.Kids {
		if k.XMLName.Local != "annotation" {
			out = append(out, k)
		}
	}
	return out
}

var builtinTypes = []string{"string", "boolean", "decimal", "date", "dateTime", "time", "gYear", "gYearMonth", "base64Binary"}

func readSchema(data []byte) (*genSchema, error) {
	var root rawNode
	if err := xml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	s := &genSchema{ns: root.attr("targetNamespace"), simple: map[string]*genSimple{}, complex: map[string]*genComplex{}}
	for _, b := range builtinTypes {
		s.simple["xs:"+b] = &genSimple{name: "xs:" + b, prim: b, minLen: -1, maxLen: -1, total: -1, fraction: -1}
	}
	simpleDecls := map[string]rawNode{}
	var complexDecls []rawNode
	for _, c := range root.children() {
		switch c.XMLName.Local {
		case "element":
			if s.root != "" {
				return nil, fmt.Errorf("more than one global element")
			}
			s.root, s.rootType = c.attr("name"), c.attr("type")
		case "simpleType":
			simpleDecls[c.attr("name")] = c
		case "complexType":
			complexDecls = append(complexDecls, c)
		default:
			return nil, fmt.Errorf("unknown top-level construct %s", c.XMLName.Local)
		}
	}
	var resolve func(name string) (*genSimple, error)
	resolve = func(name string) (*genSimple, error) {
		if t := s.simple[name]; t != nil {
			return t, nil
		}
		decl, ok := simpleDecls[name]
		if !ok {
			return nil, fmt.Errorf("unknown simple type %s", name)
		}
		kids := decl.children()
		if len(kids) != 1 || kids[0].XMLName.Local != "restriction" {
			return nil, fmt.Errorf("simple type %s is not a restriction", name)
		}
		base, err := resolve(kids[0].attr("base"))
		if err != nil {
			return nil, err
		}
		t := *base
		t.name = name
		t.patterns, t.enum = nil, slices.Clone(base.enum)
		for _, f := range kids[0].children() {
			v := f.attr("value")
			n, numErr := strconv.Atoi(v)
			switch f.XMLName.Local {
			case "pattern":
				t.patterns = append(t.patterns, v)
				continue
			case "enumeration":
				t.enum = append(t.enum, v)
				continue
			case "minInclusive":
				t.minInc = v
				continue
			case "minLength":
				t.minLen = n
			case "maxLength":
				t.maxLen = n
			case "totalDigits":
				t.total = n
			case "fractionDigits":
				t.fraction = n
			default:
				return nil, fmt.Errorf("unknown facet %s", f.XMLName.Local)
			}
			if numErr != nil {
				return nil, numErr
			}
		}
		if t.patterns == nil {
			t.patterns = base.patterns
		}
		s.simple[name] = &t
		return &t, nil
	}
	for name := range simpleDecls {
		if _, err := resolve(name); err != nil {
			return nil, err
		}
	}
	for _, decl := range complexDecls {
		ct := &genComplex{name: decl.attr("name")}
		s.complex[ct.name] = ct
		kids := decl.children()
		switch {
		case len(kids) != 1:
			return nil, fmt.Errorf("complex type %s: expected one child", ct.name)
		case kids[0].XMLName.Local == "simpleContent":
			ext := kids[0].children()
			if len(ext) != 1 || ext[0].XMLName.Local != "extension" {
				return nil, fmt.Errorf("complex type %s: unsupported simpleContent", ct.name)
			}
			var err error
			if ct.content, err = resolve(ext[0].attr("base")); err != nil {
				return nil, err
			}
			for _, a := range ext[0].children() {
				typ, err := resolve(a.attr("type"))
				if err != nil || a.XMLName.Local != "attribute" {
					return nil, fmt.Errorf("complex type %s: unsupported attribute: %v", ct.name, err)
				}
				ct.attrs = append(ct.attrs, genAttr{a.attr("name"), typ, a.attr("use") == "required"})
			}
		default:
			var err error
			if ct.root, err = readParticle(kids[0]); err != nil {
				return nil, fmt.Errorf("complex type %s: %w", ct.name, err)
			}
		}
	}
	return s, nil
}

func readParticle(n rawNode) (*particle, error) {
	p := &particle{kind: n.XMLName.Local, min: 1, max: 1, name: n.attr("name"), typeName: n.attr("type"), wildNS: n.attr("namespace")}
	var err error
	if v := n.attr("minOccurs"); v != "" {
		if p.min, err = strconv.Atoi(v); err != nil {
			return nil, err
		}
	}
	switch v := n.attr("maxOccurs"); v {
	case "":
	case "unbounded":
		p.max = unboundedOccurs
	default:
		if p.max, err = strconv.Atoi(v); err != nil {
			return nil, err
		}
	}
	switch p.kind {
	case "element", "any":
	case "sequence", "choice":
		for _, k := range n.children() {
			c, err := readParticle(k)
			if err != nil {
				return nil, err
			}
			p.kids = append(p.kids, c)
		}
	default:
		return nil, fmt.Errorf("unknown particle %s", p.kind)
	}
	if strings.HasPrefix(p.kind, "choice") && len(p.kids) == 0 {
		return nil, fmt.Errorf("empty choice")
	}
	return p, nil
}
