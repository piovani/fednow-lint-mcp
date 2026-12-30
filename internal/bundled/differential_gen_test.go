package bundled_test

import (
	"encoding/base64"
	"fmt"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	foreignNS = "urn:example:fake:foreign"
	dsigNS    = "http://www.w3.org/2000/09/xmldsig#"
)

// xnode is one element of a synthetic instance.
type xnode struct {
	name     string
	ns       string
	attrs    []xattr
	kids     []*xnode
	text     string
	raw      string // written verbatim as content instead of text
	ct       *genComplex
	simple   *genSimple // type of the text content
	particle *particle  // the particle that produced the element
}

type xattr struct{ name, value string }

func (n *xnode) clone() *xnode {
	c := *n
	c.attrs = slices.Clone(n.attrs)
	c.kids = make([]*xnode, len(n.kids))
	for i, k := range n.kids {
		c.kids[i] = k.clone()
	}
	return &c
}

// walk visits n and its descendants with the child indexes leading to each.
func (n *xnode) walk(path []int, visit func(*xnode, []int)) {
	visit(n, path)
	for i, k := range n.kids {
		k.walk(append(slices.Clip(path), i), visit)
	}
}

func (n *xnode) at(path []int) *xnode {
	for _, i := range path {
		n = n.kids[i]
	}
	return n
}

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#13;")

var attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;", "\r", "&#13;", "\n", "&#10;", "\t", "&#9;")

func (n *xnode) write(b *strings.Builder, parentNS string) {
	b.WriteByte('<')
	b.WriteString(n.name)
	if n.ns != parentNS {
		b.WriteString(` xmlns="` + n.ns + `"`)
	}
	for _, a := range n.attrs {
		b.WriteString(" " + a.name + `="` + attrEscaper.Replace(a.value) + `"`)
	}
	if n.raw == "" && n.text == "" && len(n.kids) == 0 {
		b.WriteString("/>")
		return
	}
	b.WriteByte('>')
	if n.raw != "" {
		b.WriteString(n.raw)
	} else {
		b.WriteString(textEscaper.Replace(n.text))
	}
	for _, k := range n.kids {
		k.write(b, n.ns)
	}
	b.WriteString("</" + n.name + ">")
}

func (n *xnode) xml() string {
	var b strings.Builder
	n.write(&b, "")
	return b.String()
}

// generator builds valid instances of one schema.
type generator struct {
	s *genSchema
	// full includes optional particles; long asks for maximum-length values.
	full, long bool
	variant    int // rotates choice branches and enum values
	budget     int // elements left before falling back to minimal content
	choices    int
	cost       map[string]int
	err        error
}

const infinite = 1 << 30

// typeCost is the number of elements of the smallest instance of a type.
func (g *generator) typeCost(name string) int {
	if c, ok := g.cost[name]; ok {
		return c
	}
	ct := g.s.complex[name]
	if ct == nil || ct.root == nil {
		return 1
	}
	g.cost[name] = infinite // in progress: a cycle costs forever
	c := min(infinite, 1+g.particleCost(ct.root))
	g.cost[name] = c
	return c
}

func (g *generator) particleCost(p *particle) int {
	if p.min == 0 {
		return 0
	}
	return min(infinite, p.min*g.termCost(p))
}

func (g *generator) termCost(p *particle) int {
	switch p.kind {
	case "element":
		return g.typeCost(p.typeName)
	case "any":
		return 1
	case "sequence":
		total := 0
		for _, k := range p.kids {
			total = min(infinite, total+g.particleCost(k))
		}
		return total
	}
	best := infinite
	for _, k := range p.kids {
		best = min(best, max(g.particleCost(k), g.termCost(k)))
	}
	return best
}

func (g *generator) element(name, typeName string, depth int) *xnode {
	n := &xnode{name: name, ns: g.s.ns}
	g.budget--
	if ct := g.s.complex[typeName]; ct != nil {
		n.ct = ct
		g.fill(n, ct, depth, g.full && g.budget > 0 && depth < 14)
		return n
	}
	t := g.s.simple[typeName]
	if t == nil {
		g.err = fmt.Errorf("unknown type %s", typeName)
		return n
	}
	n.simple, n.text = t, g.value(t)
	return n
}

// fill writes the content of an element of type ct.
func (g *generator) fill(n *xnode, ct *genComplex, depth int, optional bool) {
	n.kids, n.attrs = nil, nil
	if ct.content != nil {
		n.simple, n.text = ct.content, g.value(ct.content)
		for _, a := range ct.attrs {
			if a.required || optional {
				n.attrs = append(n.attrs, xattr{a.name, g.value(a.typ)})
			}
		}
		return
	}
	g.particle(n, ct.root, depth, optional)
}

func (g *generator) particle(n *xnode, p *particle, depth int, optional bool) {
	count := p.min
	if optional && count == 0 && p.max != 0 {
		count = 1
		if p.kind == "element" && g.typeCost(p.typeName) >= infinite {
			count = 0
		}
	}
	for range count {
		switch p.kind {
		case "element":
			c := g.element(p.name, p.typeName, depth+1)
			c.particle = p
			n.kids = append(n.kids, c)
		case "any":
			n.kids = append(n.kids, wildcardElement(p))
		case "sequence":
			for _, k := range p.kids {
				g.particle(n, k, depth, optional)
			}
		case "choice":
			g.particle(n, g.branch(p, optional), depth, optional)
		}
	}
}

func wildcardElement(p *particle) *xnode {
	ns := foreignNS
	if p.wildNS == dsigNS {
		ns = dsigNS
	}
	return &xnode{name: "FakeExtension", ns: ns, text: "FAKE", particle: p}
}

// branch picks one alternative of a choice and makes it mandatory.
func (g *generator) branch(p *particle, optional bool) *particle {
	var picked *particle
	if optional {
		g.choices++
		picked = p.kids[(g.variant+g.choices-1)%len(p.kids)]
		if g.termCost(picked) >= infinite {
			picked = nil
		}
	} else if g.full {
		picked = p.kids[g.variant%len(p.kids)]
		if g.termCost(picked) > 8 {
			picked = nil
		}
	}
	if picked == nil {
		for _, k := range p.kids {
			if picked == nil || g.termCost(k) < g.termCost(picked) {
				picked = k
			}
		}
	}
	forced := *picked
	forced.min = max(1, picked.min)
	return &forced
}

// instance builds a whole document.
func (g *generator) instance() *xnode {
	g.choices = 0
	return g.element(g.s.root, g.s.rootType, 0)
}

type step struct {
	typeName string // of the parent
	p        *particle
}

// paths returns, for every reachable complex type, the shortest way to it from
// the root, and the reachable types in breadth-first order.
func (g *generator) paths() (map[string][]step, []string) {
	paths := map[string][]step{g.s.rootType: nil}
	order := []string{g.s.rootType}
	for i := 0; i < len(order); i++ {
		parent := order[i]
		var visit func(*particle)
		visit = func(p *particle) {
			if p.kind == "element" && g.s.complex[p.typeName] != nil {
				if _, seen := paths[p.typeName]; !seen {
					paths[p.typeName] = append(slices.Clip(paths[parent]), step{parent, p})
					order = append(order, p.typeName)
				}
			}
			for _, k := range p.kids {
				visit(k)
			}
		}
		if ct := g.s.complex[parent]; ct.root != nil {
			visit(ct.root)
		}
	}
	return paths, order
}

// targeted builds a minimal document that leads to the named type and there has
// all optional content, choosing alternative variant in each choice.
func (g *generator) targeted(path []step, typeName string, variant int) (*xnode, error) {
	g.full, g.long, g.variant, g.budget, g.choices = false, false, 0, infinite, 0
	root := g.element(g.s.root, g.s.rootType, 0)
	n := root
	for _, st := range path {
		var next *xnode
		for _, k := range n.kids {
			if k.particle != nil && k.particle.name == st.p.name && k.ct != nil && k.ct.name == st.p.typeName {
				next = k
				break
			}
		}
		if next == nil {
			// The step is optional or in another branch: rebuild the parent around it.
			kids, ok := g.through(n.ct.root, st.p)
			if !ok {
				return nil, fmt.Errorf("no way to %s in %s", st.p.name, n.ct.name)
			}
			n.kids = kids
			for _, k := range kids {
				if k.particle != nil && k.particle.name == st.p.name {
					next = k
					break
				}
			}
		}
		n = next
	}
	g.variant = variant
	ct := g.s.complex[typeName]
	g.fill(n, ct, 0, true)
	return root, g.err
}

// through builds minimal content for p that contains target.
func (g *generator) through(p, target *particle) ([]*xnode, bool) {
	if p == target {
		c := g.element(p.name, p.typeName, 1)
		c.particle = p
		return []*xnode{c}, true
	}
	contains := func(k *particle) bool { return containsParticle(k, target) }
	switch p.kind {
	case "choice":
		if i := slices.IndexFunc(p.kids, contains); i >= 0 {
			return g.through(p.kids[i], target)
		}
	case "sequence":
		if !contains(p) {
			break
		}
		var out []*xnode
		for _, k := range p.kids {
			if contains(k) {
				sub, _ := g.through(k, target)
				out = append(out, sub...)
				continue
			}
			tmp := &xnode{}
			g.particle(tmp, k, 0, false)
			out = append(out, tmp.kids...)
		}
		return out, true
	}
	return nil, false
}

func containsParticle(p, target *particle) bool {
	return p == target || slices.ContainsFunc(p.kids, func(k *particle) bool { return containsParticle(k, target) })
}

// choiceWidth is the largest number of alternatives of any choice below p.
func choiceWidth(p *particle) int {
	if p == nil {
		return 1
	}
	width := 1
	if p.kind == "choice" {
		width = len(p.kids)
	}
	for _, k := range p.kids {
		width = max(width, choiceWidth(k))
	}
	return width
}

// value returns an obviously fake value satisfying t.
func (g *generator) value(t *genSimple) string {
	if len(t.enum) > 0 {
		return t.enum[g.variant%len(t.enum)]
	}
	switch t.prim {
	case "boolean":
		return "true"
	case "decimal":
		if g.long && t.total > 0 {
			frac := max(t.fraction, 0)
			v := strings.Repeat("9", t.total-frac)
			if frac > 0 {
				v += "." + strings.Repeat("9", frac)
			}
			return v
		}
		return "1"
	case "date":
		return "2000-01-01"
	case "dateTime":
		return "2000-01-01T00:00:00Z"
	case "time":
		return "00:00:00Z"
	case "gYear":
		return "2000"
	case "gYearMonth":
		return "2000-01"
	case "base64Binary":
		return base64.StdEncoding.EncodeToString([]byte("FAKE"))
	}
	if len(t.patterns) > 0 {
		v, err := fromPattern(t.patterns[0], g.long, t.maxLen)
		if err != nil {
			g.err = fmt.Errorf("type %s: %w", t.name, err)
		}
		return v
	}
	n := max(t.minLen, 4)
	if g.long && t.maxLen >= 0 {
		n = min(t.maxLen, 2000)
	}
	if t.maxLen >= 0 {
		n = min(n, t.maxLen)
	}
	return fill("FAKE", n)
}

func fill(unit string, runes int) string {
	s := strings.Repeat(unit, runes/utf8.RuneCountInString(unit)+1)
	return string([]rune(s)[:runes])
}

// fromPattern builds the shortest or a long string matching an XSD pattern. The
// bundled patterns use only syntax that Go reads the same way.
func fromPattern(pattern string, long bool, maxLen int) (string, error) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", err
	}
	out, err := expand(re, long)
	if err != nil {
		return "", err
	}
	if long && maxLen >= 0 && utf8.RuneCountInString(out) > maxLen {
		return fromPattern(pattern, false, maxLen)
	}
	return out, nil
}

func expand(re *syntax.Regexp, long bool) (string, error) {
	switch re.Op {
	case syntax.OpLiteral:
		return string(re.Rune), nil
	case syntax.OpEmptyMatch:
		return "", nil
	case syntax.OpCharClass:
		for _, preferred := range "X0a89-" {
			for i := 0; i < len(re.Rune); i += 2 {
				if preferred >= re.Rune[i] && preferred <= re.Rune[i+1] {
					return string(preferred), nil
				}
			}
		}
		return string(re.Rune[0]), nil
	case syntax.OpCapture:
		return expand(re.Sub[0], long)
	case syntax.OpConcat:
		var b strings.Builder
		for _, sub := range re.Sub {
			s, err := expand(sub, long)
			if err != nil {
				return "", err
			}
			b.WriteString(s)
		}
		return b.String(), nil
	case syntax.OpAlternate:
		return expand(re.Sub[0], long)
	case syntax.OpQuest, syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		low, high := re.Min, re.Max
		switch re.Op {
		case syntax.OpQuest:
			low, high = 0, 1
		case syntax.OpStar:
			low, high = 0, 8
		case syntax.OpPlus:
			low, high = 1, 8
		}
		count := low
		if long && high >= 0 {
			count = high
		}
		s, err := expand(re.Sub[0], long)
		return strings.Repeat(s, count), err
	}
	return "", fmt.Errorf("unsupported pattern operator %v", re.Op)
}
