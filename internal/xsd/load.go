package xsd

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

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

type loader struct {
	s            *Schema
	simpleDecls  map[string]element
	complexDecls map[string]element
	simple       map[string]*simpleType // nil value while being compiled
	complex      map[string]*complexType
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

func compile(n *xmltree.Node) (*Schema, error) {
	if n.Name != (xml.Name{Space: xsdNS, Local: "schema"}) {
		return nil, errors.New("root element is not an XML Schema <schema>")
	}
	root := inScope(n, map[string]string{"xml": xmlNS})
	a, err := root.attrs("targetNamespace", "elementFormDefault", "attributeFormDefault", "version")
	if err != nil {
		return nil, err
	}
	switch {
	case a["targetNamespace"] == "":
		return nil, root.errorf("missing targetNamespace")
	case a["elementFormDefault"] != "qualified":
		return nil, root.errorf("elementFormDefault must be qualified")
	case a["attributeFormDefault"] != "" && a["attributeFormDefault"] != "unqualified":
		return nil, root.errorf("attributeFormDefault must be unqualified")
	}
	l := &loader{
		s:            &Schema{namespace: a["targetNamespace"], elements: map[string]elemType{}},
		simpleDecls:  map[string]element{},
		complexDecls: map[string]element{},
		simple:       map[string]*simpleType{},
		complex:      map[string]*complexType{},
	}
	// Declare every type before compiling any, since references go forwards.
	tops, err := root.children()
	if err != nil {
		return nil, err
	}
	var elements []element
	var typeNames []string
	for _, c := range tops {
		var decls map[string]element
		switch c.Name.Local {
		case "element":
			elements = append(elements, c)
			continue
		case "simpleType":
			decls = l.simpleDecls
		case "complexType":
			decls = l.complexDecls
		default:
			return nil, root.unsupported(c)
		}
		a, err := c.attrs("name")
		if err != nil {
			return nil, err
		}
		name := a["name"]
		if err := checkName(c, name); err != nil {
			return nil, err
		}
		_, isSimple := l.simpleDecls[name]
		_, isComplex := l.complexDecls[name]
		if isSimple || isComplex {
			return nil, c.errorf("duplicate type %s", name)
		}
		decls[name] = c
		typeNames = append(typeNames, name)
		if c.Name.Local == "complexType" {
			l.complex[name] = &complexType{}
		}
	}
	for _, name := range typeNames {
		if e, ok := l.simpleDecls[name]; ok {
			_, err = l.simpleByName(e, name)
		} else {
			err = l.complexInto(l.complexDecls[name], l.complex[name])
		}
		if err != nil {
			return nil, fmt.Errorf("type %s: %w", name, err)
		}
	}
	for _, e := range elements {
		name, typ, err := l.elementDecl(e, "name", "type")
		if err != nil {
			return nil, err
		}
		if _, dup := l.s.elements[name]; dup {
			return nil, e.errorf("duplicate element %s", name)
		}
		l.s.elements[name] = typ
		l.s.rootNames = append(l.s.rootNames, name)
	}
	if len(elements) == 0 {
		return nil, root.errorf("no global element")
	}
	return l.s, nil
}

func (l *loader) elementDecl(e element, allowed ...string) (string, elemType, error) {
	a, err := e.attrs(allowed...)
	if err != nil {
		return "", elemType{}, err
	}
	if err := checkName(e, a["name"]); err != nil {
		return "", elemType{}, err
	}
	kids, err := e.children()
	if err != nil {
		return "", elemType{}, err
	}
	if len(kids) > 0 {
		return "", elemType{}, e.unsupported(kids[0])
	}
	if a["type"] == "" {
		return "", elemType{}, e.errorf("element %s has no type attribute", a["name"])
	}
	typ, err := l.typeRef(e, a["type"])
	return a["name"], typ, err
}

// qname resolves a QName to a built-in (builtin true) or a name in the target
// namespace.
func (l *loader) qname(e element, q string) (local string, builtin bool, err error) {
	q = collapse(q)
	prefix, local, found := strings.Cut(q, ":")
	if !found {
		prefix, local = "", q
	}
	ns, ok := e.scope[prefix]
	switch {
	case !ok && prefix != "":
		return "", false, e.errorf("undeclared prefix in %q", q)
	case ns == xsdNS:
		return local, true, nil
	case ns != l.s.namespace:
		return "", false, e.errorf("type %q is not in the target namespace", q)
	}
	return local, false, nil
}

func (l *loader) typeRef(e element, q string) (elemType, error) {
	name, builtin, err := l.qname(e, q)
	if err != nil {
		return elemType{}, err
	}
	if !builtin {
		if ct := l.complex[name]; ct != nil {
			return elemType{complex: ct}, nil
		}
	}
	st, err := l.simpleRef(e, q)
	return elemType{simple: st}, err
}

func (l *loader) simpleRef(e element, q string) (*simpleType, error) {
	name, builtin, err := l.qname(e, q)
	if err != nil {
		return nil, err
	}
	if builtin {
		if t := builtins[name]; t != nil {
			return t, nil
		}
		return nil, e.errorf("unsupported built-in type %s", name)
	}
	if _, ok := l.simpleDecls[name]; !ok {
		return nil, e.errorf("unknown simple type %s", name)
	}
	return l.simpleByName(e, name)
}

const maxTypeChain = 64

func (l *loader) simpleByName(from element, name string) (*simpleType, error) {
	if t, seen := l.simple[name]; seen {
		if t == nil {
			return nil, from.errorf("circular simple type %s", name)
		}
		return t, nil
	}
	if len(l.simple) > 0 {
		open := 0
		for _, t := range l.simple {
			if t == nil {
				open++
			}
		}
		if open >= maxTypeChain {
			return nil, from.errorf("simple type chain is too long")
		}
	}
	l.simple[name] = nil
	r, err := l.simpleDecls[name].only("restriction")
	if err != nil {
		return nil, err
	}
	a, err := r.attrs("base")
	if err != nil {
		return nil, err
	}
	base, err := l.simpleRef(r, a["base"])
	if err != nil {
		return nil, err
	}
	t := &simpleType{prim: base.prim, base: base, facets: noFacets()}
	kids, err := r.children()
	if err != nil {
		return nil, err
	}
	for _, c := range kids {
		if err := addFacet(t, c); err != nil {
			return nil, err
		}
	}
	l.simple[name] = t
	return t, nil
}

func addFacet(t *simpleType, c element) error {
	facet := c.Name.Local
	isLength := t.prim == primString || t.prim == primBase64Binary
	isNumber := t.prim == primDecimal
	var applies bool
	var length *int
	var bound **decimal
	switch facet {
	case "pattern":
		applies = true
	case "enumeration":
		applies = t.prim == primString || isNumber
	case "length":
		applies, length = isLength, &t.length
	case "minLength":
		applies, length = isLength, &t.minLength
	case "maxLength":
		applies, length = isLength, &t.maxLength
	case "totalDigits":
		applies, length = isNumber, &t.totalDigits
	case "fractionDigits":
		applies, length = isNumber, &t.fractionDigits
	case "minInclusive":
		applies, bound = isNumber, &t.minInc
	case "maxInclusive":
		applies, bound = isNumber, &t.maxInc
	case "minExclusive":
		applies, bound = isNumber, &t.minExc
	case "maxExclusive":
		applies, bound = isNumber, &t.maxExc
	default:
		return c.errorf("unsupported facet %s", facet)
	}
	if !applies {
		return c.errorf("facet %s is not supported on %s", facet, t.prim)
	}
	a, err := c.attrs("value")
	if err != nil {
		return err
	}
	if kids, err := c.children(); err != nil {
		return err
	} else if len(kids) > 0 {
		return c.unsupported(kids[0])
	}
	v, ok := a["value"]
	if !ok {
		return c.errorf("facet %s has no value", facet)
	}
	switch {
	case facet == "pattern":
		re, err := compilePattern(v)
		if err != nil {
			return c.errorf("%w", err)
		}
		t.patterns = append(t.patterns, re)
		t.patternSrc = append(t.patternSrc, v)
	case facet == "enumeration":
		if t.base.check(v) != "" {
			return c.errorf("enumeration value %q is not valid for the base type", v)
		}
		if isNumber {
			d, _ := parseDecimal(collapse(v))
			v = d.String()
		}
		t.enum = append(t.enum, v)
	case bound != nil:
		d, ok := parseDecimal(collapse(v))
		if !ok || *bound != nil {
			return c.errorf("invalid or repeated %s", facet)
		}
		*bound = &d
	default:
		n, err := strconv.Atoi(collapse(v))
		if err != nil || n < 0 || *length >= 0 || facet == "totalDigits" && n == 0 {
			return c.errorf("invalid or repeated %s", facet)
		}
		*length = n
	}
	return nil
}

func (l *loader) complexInto(e element, ct *complexType) error {
	kids, err := e.children()
	if err != nil {
		return err
	}
	var root *particle
	if len(kids) > 0 {
		switch kind := kids[0].Name.Local; {
		case kind != "sequence" && kind != "choice" && kind != "simpleContent":
			return e.unsupported(kids[0])
		case len(kids) > 1:
			return e.unsupported(kids[1])
		case kind == "simpleContent":
			return l.simpleContent(kids[0], ct)
		}
		if root, err = l.particle(kids[0]); err != nil {
			return err
		}
	}
	if ct.model, err = compileModel(root, l.s.namespace); err != nil {
		return e.errorf("%w", err)
	}
	return nil
}

func (l *loader) simpleContent(e element, ct *complexType) error {
	if _, err := e.attrs(); err != nil {
		return err
	}
	ext, err := e.only("extension")
	if err != nil {
		return err
	}
	a, err := ext.attrs("base")
	if err != nil {
		return err
	}
	if ct.simple, err = l.simpleRef(ext, a["base"]); err != nil {
		return err
	}
	kids, err := ext.children()
	if err != nil {
		return err
	}
	for _, c := range kids {
		if c.Name.Local != "attribute" {
			return ext.unsupported(c)
		}
		a, err := c.attrs("name", "type", "use")
		if err != nil {
			return err
		}
		if sub, err := c.children(); err != nil {
			return err
		} else if len(sub) > 0 {
			return c.unsupported(sub[0])
		}
		if err := checkName(c, a["name"]); err != nil {
			return err
		}
		if use := a["use"]; use != "" && use != "optional" && use != "required" {
			return c.errorf("unsupported attribute use %q", use)
		}
		if slices.ContainsFunc(ct.attrs, func(x attribute) bool { return x.name == a["name"] }) {
			return c.errorf("duplicate attribute %s", a["name"])
		}
		typ, err := l.simpleRef(c, a["type"])
		if err != nil {
			return err
		}
		ct.attrs = append(ct.attrs, attribute{a["name"], typ, a["use"] == "required"})
	}
	return nil
}

func occurs(e element, a map[string]string) (low, high int, err error) {
	low, high = 1, 1
	if v, ok := a["minOccurs"]; ok {
		if low, err = strconv.Atoi(collapse(v)); err != nil || low < 0 {
			return 0, 0, e.errorf("invalid minOccurs")
		}
	}
	if v, ok := a["maxOccurs"]; ok {
		if collapse(v) == "unbounded" {
			return low, unbounded, nil
		}
		if high, err = strconv.Atoi(collapse(v)); err != nil || high < 0 {
			return 0, 0, e.errorf("invalid maxOccurs")
		}
	}
	if low > high {
		return 0, 0, e.errorf("minOccurs is greater than maxOccurs")
	}
	return low, high, nil
}

// particle reads an element, any, sequence or choice. Nesting is bounded by
// xmltree.MaxDepth.
func (l *loader) particle(e element) (*particle, error) {
	p := &particle{}
	var a map[string]string
	var err error
	switch e.Name.Local {
	case "element":
		p.kind, p.leaf = kindElement, &leaf{}
		if p.leaf.name, p.leaf.typ, err = l.elementDecl(e, "name", "type", "minOccurs", "maxOccurs"); err != nil {
			return nil, err
		}
		a, err = e.attrs("name", "type", "minOccurs", "maxOccurs")
	case "any":
		p.kind = kindWildcard
		a, err = e.attrs("namespace", "processContents", "minOccurs", "maxOccurs")
		if err == nil {
			p.leaf, err = wildcard(e, a, l.s.namespace)
		}
	case "sequence", "choice":
		p.kind = kindSequence
		if e.Name.Local == "choice" {
			p.kind = kindChoice
		}
		a, err = e.attrs("minOccurs", "maxOccurs")
		if err != nil {
			return nil, err
		}
		kids, err := e.children()
		if err != nil {
			return nil, err
		}
		for _, c := range kids {
			child, err := l.particle(c)
			if err != nil {
				return nil, err
			}
			p.children = append(p.children, child)
		}
	default:
		return nil, e.errorf("unsupported construct %s", e.Name.Local)
	}
	if err != nil {
		return nil, err
	}
	if p.min, p.max, err = occurs(e, a); err != nil {
		return nil, err
	}
	return p, nil
}

func wildcard(e element, a map[string]string, target string) (*leaf, error) {
	if kids, err := e.children(); err != nil {
		return nil, err
	} else if len(kids) > 0 {
		return nil, e.unsupported(kids[0])
	}
	l := &leaf{wildcard: true}
	ns, present := a["namespace"]
	switch collapse(ns) {
	case "##any":
	case "##other":
		l.otherNS = true
	default:
		if !present {
			break // the default is ##any
		}
		for _, uri := range strings.FieldsFunc(ns, isSpace) {
			switch {
			case uri == "##targetNamespace":
				uri = target
			case uri == "##local":
				uri = ""
			case strings.HasPrefix(uri, "##"):
				return nil, e.errorf("unsupported wildcard namespace %q", ns)
			}
			l.uris = append(l.uris, uri)
		}
		if l.uris == nil {
			return nil, e.errorf("empty wildcard namespace")
		}
		slices.Sort(l.uris)
		l.uris = slices.Compact(l.uris)
	}
	switch a["processContents"] {
	case "lax":
	case "skip":
		l.skip = true
	default:
		return nil, e.errorf("processContents must be lax or skip (strict is not supported)")
	}
	return l, nil
}
