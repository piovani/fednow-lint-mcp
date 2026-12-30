package xsd

import (
	"errors"
	"fmt"
	"slices"

	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

// Content models are compiled to an NFA and matched by tracking the set of live
// states, so matching never backtracks.

const (
	maxStates = 10_000
	unbounded = -1
)

type particleKind int

const (
	kindElement particleKind = iota
	kindWildcard
	kindSequence
	kindChoice
)

type particle struct {
	kind     particleKind
	min, max int
	leaf     *leaf
	children []*particle
}

// leaf consumes one child element: a declared element or a wildcard.
type leaf struct {
	name     string // empty for a wildcard
	typ      elemType
	otherNS  bool     // wildcard namespace="##other"
	uris     []string // wildcard namespace list, nil for ##any and ##other; "" is no namespace
	skip     bool     // wildcard processContents="skip"
	wildcard bool
}

func (l *leaf) matches(n *xmltree.Node, target string) bool {
	if l.wildcard {
		if l.uris != nil {
			return slices.Contains(l.uris, n.Name.Space)
		}
		return !l.otherNS || (n.Name.Space != "" && n.Name.Space != target)
	}
	return n.Name.Space == target && n.Name.Local == l.name
}

type state struct {
	eps  []int
	leaf *leaf
	next int // state reached by consuming leaf
}

type model struct {
	states        []state
	start, accept int
	byName        map[string]*leaf
	wildcard      *leaf
}

var errTooLarge = errors.New("content model is too large")

type builder struct {
	m      *model
	target string
	err    error
}

func compileModel(root *particle, target string) (*model, error) {
	b := &builder{m: &model{byName: map[string]*leaf{}}, target: target}
	if root == nil {
		root = &particle{kind: kindSequence, min: 1, max: 1}
	}
	b.m.start, b.m.accept = b.build(root)
	if b.err != nil {
		return nil, b.err
	}
	return b.m, nil
}

func (b *builder) state() int {
	if len(b.m.states) >= maxStates {
		if b.err == nil {
			b.err = errTooLarge
		}
		return 0
	}
	b.m.states = append(b.m.states, state{})
	return len(b.m.states) - 1
}

func (b *builder) eps(from, to int) { b.m.states[from].eps = append(b.m.states[from].eps, to) }

// build adds p with its occurrence bounds and returns its entry and exit.
func (b *builder) build(p *particle) (in, out int) {
	in = b.state()
	cur := in
	// Every copy allocates a state, so the cap also bounds these loops.
	for i := 0; i < p.min && b.err == nil; i++ {
		x, y := b.term(p)
		b.eps(cur, x)
		cur = y
	}
	out = b.state()
	if b.err != nil {
		return 0, 0
	}
	if p.max == unbounded {
		loop := b.state()
		x, y := b.term(p)
		b.eps(cur, loop)
		b.eps(loop, x)
		b.eps(y, loop)
		b.eps(loop, out)
		return in, out
	}
	for i := p.min; i < p.max && b.err == nil; i++ {
		x, y := b.term(p)
		b.eps(cur, out)
		b.eps(cur, x)
		cur = y
	}
	b.eps(cur, out)
	return in, out
}

// term adds exactly one occurrence of p.
func (b *builder) term(p *particle) (in, out int) {
	in = b.state()
	if b.err != nil {
		return 0, 0
	}
	switch p.kind {
	case kindSequence:
		out = in
		for _, c := range p.children {
			x, y := b.build(c)
			b.eps(out, x)
			out = y
		}
	case kindChoice:
		out = b.state()
		for _, c := range p.children {
			x, y := b.build(c)
			b.eps(in, x)
			b.eps(y, out)
		}
	default:
		out = b.state()
		b.register(p.leaf)
		b.m.states[in].leaf, b.m.states[in].next = p.leaf, out
	}
	return in, out
}

// register rejects models where a child could be matched by two different
// declarations. This is stricter than XSD's Unique Particle Attribution in
// that position in the model is not taken into account.
func (b *builder) register(l *leaf) {
	m := b.m
	var clash string
	if l.wildcard {
		switch {
		case m.wildcard != nil && (m.wildcard.otherNS != l.otherNS || m.wildcard.skip != l.skip || !slices.Equal(m.wildcard.uris, l.uris)):
			clash = "two different wildcards"
		case b.takesTarget(l) && len(m.byName) > 0:
			clash = "wildcard overlaps elements"
		}
		m.wildcard = l
	} else {
		switch old := m.byName[l.name]; {
		case old != nil && old.typ != l.typ:
			clash = "element " + l.name + " declared with two types"
		case m.wildcard != nil && b.takesTarget(m.wildcard):
			clash = "wildcard overlaps elements"
		}
		m.byName[l.name] = l
	}
	if clash != "" && b.err == nil {
		b.err = fmt.Errorf("ambiguous content model: %s", clash)
	}
}

// takesTarget reports whether a wildcard can match a declared element.
func (b *builder) takesTarget(l *leaf) bool {
	return !l.otherNS && (l.uris == nil || slices.Contains(l.uris, b.target))
}

// matcher is the per-validation working memory for one model.
type matcher struct {
	m         *model
	mark      []int
	gen       int
	live      []int // states waiting to consume an element
	accepting bool
}

func (x *matcher) add(s int) {
	if x.mark[s] == x.gen {
		return
	}
	x.mark[s] = x.gen
	if s == x.m.accept {
		x.accepting = true
	}
	st := &x.m.states[s]
	if st.leaf != nil {
		x.live = append(x.live, s)
	}
	for _, e := range st.eps {
		x.add(e)
	}
}

// expected describes, from the schema only, what may come next.
func (x *matcher) expected(target string) string {
	states := slices.Clone(x.live)
	slices.Sort(states)
	var names []string
	for _, s := range states {
		l := x.m.states[s].leaf
		name := l.name
		if l.wildcard {
			name = "any element"
			if l.uris != nil {
				uris := slices.Clone(l.uris)
				for i, u := range uris {
					if u == "" {
						uris[i] = "no namespace"
					}
				}
				name = "any element from " + list(uris, " or ")
			}
			if l.otherNS {
				name = "any element from a namespace other than " + target
			}
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if x.accepting {
		names = append(names, "the end of the element")
	}
	if len(names) == 0 {
		return "nothing"
	}
	return list(names, " or ")
}
