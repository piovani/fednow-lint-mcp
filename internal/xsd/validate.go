package xsd

import (
	"slices"
	"strconv"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

// Violation codes.
const (
	CodeMissingElement      = "MISSING_ELEMENT"
	CodeUnexpectedElement   = "UNEXPECTED_ELEMENT"
	CodeInvalidValue        = "INVALID_VALUE"
	CodeMissingAttribute    = "MISSING_ATTRIBUTE"
	CodeUnexpectedAttribute = "UNEXPECTED_ATTRIBUTE"
	CodeUnexpectedText      = "UNEXPECTED_TEXT"
)

// MaxViolations is the most Validate returns. It is one more than 100 so that a
// caller can show 100 and know that there were more.
const MaxViolations = 101

const xsiNS = "http://www.w3.org/2001/XMLSchema-instance"

// Violation is one way a tree differs from the schema. Message is built from the
// schema only. Path necessarily contains element and attribute names from the
// document.
type Violation struct {
	Code, Path string
	Line       int
	Message    string
}

type frame struct {
	parent *frame
	node   *xmltree.Node
}

func (f *frame) path() string {
	if f == nil {
		return ""
	}
	seg := short(f.node.Name.Local)
	if f.parent != nil {
		pos, total := 0, 0
		for _, s := range f.parent.node.Children {
			if s.Name == f.node.Name {
				total++
				if s == f.node {
					pos = total
				}
			}
		}
		if total > 1 {
			seg += "[" + strconv.Itoa(pos) + "]"
		}
	}
	return f.parent.path() + "/" + seg
}

func short(name string) string {
	const limit = 64
	if len(name) > limit {
		return strings.ToValidUTF8(name[:limit], "") + "..."
	}
	return name
}

type run struct {
	s        *Schema
	out      []Violation
	matchers map[*model]*matcher
}

func (r *run) full() bool { return len(r.out) >= MaxViolations }

func (r *run) add(code string, f *frame, attr, msg string) {
	if r.full() {
		return
	}
	path := f.path()
	if attr != "" {
		path += "/@" + short(attr)
	}
	r.out = append(r.out, Violation{Code: code, Path: path, Line: f.node.Line, Message: msg})
}

// Validate checks root against the schema's global elements. It is safe for
// concurrent use. It stops after MaxViolations.
func (s *Schema) Validate(root *xmltree.Node) []Violation {
	if root == nil {
		return []Violation{{Code: CodeMissingElement, Message: "there is no element to validate"}}
	}
	r := &run{s: s, matchers: map[*model]*matcher{}}
	f := &frame{node: root}
	if typ, ok := s.elements[root.Name.Local]; ok && root.Name.Space == s.namespace {
		r.element(f, typ)
	} else {
		r.add(CodeUnexpectedElement, f, "", "root element is not declared; expected "+
			list(s.rootNames, " or ")+" in namespace "+s.namespace)
	}
	return r.out
}

func (r *run) element(f *frame, typ elemType) {
	if r.full() {
		return
	}
	ct := typ.complex
	if ct == nil {
		r.attributes(f, nil)
		r.value(f, typ.simple)
		return
	}
	r.attributes(f, ct.attrs)
	if ct.simple != nil {
		r.value(f, ct.simple)
		return
	}
	r.content(f, ct.model)
}

func (r *run) value(f *frame, t *simpleType) {
	if len(f.node.Children) > 0 {
		r.add(CodeUnexpectedElement, &frame{f, f.node.Children[0]}, "", "element is not allowed here; expected a text value")
		return
	}
	if msg := t.check(f.node.Text); msg != "" {
		r.add(CodeInvalidValue, f, "", msg)
	}
}

func (r *run) attributes(f *frame, decls []attribute) {
	var seen []string
	for _, a := range f.node.Attr {
		switch {
		case a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns"):
		case a.Name.Space == xsiNS:
			r.xsi(f, a.Name.Local)
		default:
			i := slices.IndexFunc(decls, func(d attribute) bool { return a.Name.Space == "" && d.name == a.Name.Local })
			if i < 0 {
				r.add(CodeUnexpectedAttribute, f, a.Name.Local, "attribute is not allowed here")
				continue
			}
			seen = append(seen, a.Name.Local)
			if msg := decls[i].typ.check(a.Value); msg != "" {
				r.add(CodeInvalidValue, f, a.Name.Local, msg)
			}
		}
	}
	for _, d := range decls {
		if d.required && !slices.Contains(seen, d.name) {
			r.add(CodeMissingAttribute, f, d.name, "missing required attribute "+d.name)
		}
	}
}

func (r *run) xsi(f *frame, local string) {
	if local != "schemaLocation" && local != "noNamespaceSchemaLocation" {
		r.add(CodeUnexpectedAttribute, f, local, "xsi attributes other than schema locations are not supported")
	}
}

func (r *run) matcher(m *model) *matcher {
	x := r.matchers[m]
	if x == nil {
		x = &matcher{m: m, mark: make([]int, len(m.states))}
		r.matchers[m] = x
	}
	x.reset()
	return x
}

// reset forgets the live states, ready for the next position.
func (x *matcher) reset() {
	x.gen++
	x.live, x.accepting = x.live[:0], false
}

type matched struct {
	node *xmltree.Node
	leaf *leaf
}

// content matches the children first and descends afterwards, because a model
// that contains itself shares one matcher.
func (r *run) content(f *frame, m *model) {
	r.rejectText(f, m)
	r.descend(f, r.matchChildren(f, m))
}

func (r *run) rejectText(f *frame, m *model) {
	text := f.node.Text
	empty := len(m.byName) == 0 && m.wildcard == nil
	if empty && text != "" || strings.TrimFunc(text, isSpace) != "" {
		r.add(CodeUnexpectedText, f, "", "text is not allowed in this element")
	}
}

// matchChildren checks the order and number of the children against the model
// and returns those that have a declaration to be validated with.
func (r *run) matchChildren(f *frame, m *model) []matched {
	x := r.matcher(m)
	x.add(m.start)
	found := make([]matched, 0, len(f.node.Children))
	failed := false
	var previous []int
	for _, c := range f.node.Children {
		if !failed {
			previous = append(previous[:0], x.live...)
			accepting := x.accepting
			if hit := r.step(x, previous, c); hit != nil {
				found = append(found, matched{c, hit})
				continue
			}
			failed = true
			x.live, x.accepting = append(x.live[:0], previous...), accepting
			r.unexpected(&frame{f, c}, x)
		}
		// After a mismatch, still check children that are declared here.
		if l := m.byName[c.Name.Local]; l != nil && c.Name.Space == r.s.namespace {
			found = append(found, matched{c, l})
		}
	}
	if !failed && !x.accepting {
		r.add(CodeMissingElement, f, "", "missing required element; expected "+x.expected(r.s.namespace))
	}
	return found
}

// step advances the matcher past one child and returns the leaf that took it,
// or nil when the child is not allowed at this point.
func (r *run) step(x *matcher, from []int, child *xmltree.Node) *leaf {
	x.reset()
	var hit *leaf
	for _, s := range from {
		if st := &x.m.states[s]; st.leaf.matches(child, r.s.namespace) {
			hit = st.leaf
			x.add(st.next)
		}
	}
	return hit
}

func (r *run) descend(f *frame, children []matched) {
	for _, c := range children {
		if r.full() {
			return
		}
		child := &frame{f, c.node}
		switch {
		case !c.leaf.wildcard:
			r.element(child, c.leaf.typ)
		case !c.leaf.skip:
			r.lax(child)
		}
	}
}

func (r *run) unexpected(f *frame, x *matcher) {
	msg := "element is not allowed here; expected " + x.expected(r.s.namespace)
	for _, s := range x.live {
		if l := x.m.states[s].leaf; l.name == f.node.Name.Local && f.node.Name.Space != r.s.namespace {
			msg = "element is in the wrong namespace; expected " + r.s.namespace
		}
	}
	r.add(CodeUnexpectedElement, f, "", msg)
}

// lax validates elements that have a global declaration and looks inside the
// others, as processContents="lax" requires.
func (r *run) lax(f *frame) {
	if r.full() {
		return
	}
	if typ, ok := r.s.elements[f.node.Name.Local]; ok && f.node.Name.Space == r.s.namespace {
		r.element(f, typ)
		return
	}
	for _, a := range f.node.Attr {
		if a.Name.Space == xsiNS {
			r.xsi(f, a.Name.Local)
		}
	}
	for _, c := range f.node.Children {
		r.lax(&frame{f, c})
	}
}
