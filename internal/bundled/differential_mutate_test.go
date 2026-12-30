package bundled_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// doc is one file to compare.
type doc struct {
	label     string // what was done, and where
	kind      string // mutation kind, or "base"
	value     string // the lexical value tried, for value mutations
	prim      string // the primitive of that value
	xml       string
	malformed bool // not well-formed: xmllint gives no schema verdict
}

// mutator derives single-defect documents from valid ones. Each (place, kind)
// is tried once per schema.
type mutator struct {
	g    *generator
	seen map[string]bool
	docs []doc
}

func (m *mutator) once(key string) bool {
	if m.seen[key] {
		return false
	}
	m.seen[key] = true
	return true
}

// edit applies change to a copy of the element at path.
func (m *mutator) edit(root *xnode, path []int, kind, where string, change func(*xnode)) {
	c := root.clone()
	change(c.at(path))
	m.docs = append(m.docs, doc{label: kind + " " + where, kind: kind, xml: c.xml()})
}

func (m *mutator) document(root *xnode) {
	if m.once("root") {
		m.edit(root, nil, "root-wrong-namespace", root.name, func(n *xnode) { renamespace(n, n.ns, foreignNS) })
		m.edit(root, nil, "root-no-namespace", root.name, func(n *xnode) { renamespace(n, n.ns, "") })
		m.edit(root, nil, "root-renamed", root.name, func(n *xnode) { n.name = "FakeRoot" })
		x := root.xml()
		for kind, broken := range map[string]string{
			"malformed-truncated":    x[:len(x)-3],
			"malformed-second-root":  x + "<FakeRoot/>",
			"malformed-mismatch":     strings.Replace(x, "</"+root.name+">", "</FakeRoot>", 1),
			"malformed-duplicate-at": strings.Replace(x, "<"+root.name, "<"+root.name+` a="1" a="2"`, 1),
		} {
			m.docs = append(m.docs, doc{label: kind, kind: kind, xml: broken, malformed: true})
		}
		m.docs = append(m.docs,
			doc{label: "prolog-bom-comment-pi", kind: "prolog", xml: "\ufeff<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- fake --><?fake pi?>\n" + x + "\n<!-- end -->\n"},
			doc{label: "prefixed-namespace", kind: "prefixed", xml: prefixed(root)},
		)
	}
	root.walk(nil, func(n *xnode, path []int) {
		switch {
		case n.ct != nil && n.ct.content != nil:
			m.attributes(root, n, path)
			m.values(root, n, path)
		case n.ct != nil:
			m.structure(root, n, path)
		case n.simple != nil:
			m.values(root, n, path)
		case n.particle != nil && n.particle.kind == "any":
			m.wildcard(root, n, path)
		}
	})
}

func renamespace(n *xnode, from, to string) {
	if n.ns == from {
		n.ns = to
	}
	for _, k := range n.kids {
		renamespace(k, from, to)
	}
}

// prefixed writes the document with a namespace prefix instead of a default.
func prefixed(root *xnode) string {
	var b strings.Builder
	var write func(*xnode, bool)
	write = func(n *xnode, top bool) {
		if n.ns != root.ns { // wildcard content keeps its own default namespace
			n.write(&b, "")
			return
		}
		b.WriteString("<p:" + n.name)
		if top {
			b.WriteString(` xmlns:p="` + n.ns + `"`)
		}
		for _, a := range n.attrs {
			b.WriteString(" " + a.name + `="` + attrEscaper.Replace(a.value) + `"`)
		}
		b.WriteString(">" + textEscaper.Replace(n.text))
		for _, k := range n.kids {
			write(k, false)
		}
		b.WriteString("</p:" + n.name + ">")
	}
	write(root, true)
	return b.String()
}

func (m *mutator) structure(root, n *xnode, path []int) {
	ct := n.ct.name
	if m.once("ct " + ct) {
		unknown := func() *xnode { return &xnode{name: "FakeUnknown", ns: n.ns, text: "FAKE"} }
		m.edit(root, path, "extra-element-end", ct, func(e *xnode) { e.kids = append(e.kids, unknown()) })
		m.edit(root, path, "extra-element-start", ct, func(e *xnode) { e.kids = slices.Insert(e.kids, 0, unknown()) })
		m.edit(root, path, "extra-foreign-element", ct, func(e *xnode) {
			e.kids = append(e.kids, &xnode{name: "FakeExtension", ns: foreignNS, text: "FAKE"})
		})
		m.edit(root, path, "empty-content", ct, func(e *xnode) { e.kids = nil })
		m.edit(root, path, "extra-attribute", ct, func(e *xnode) { e.attrs = append(e.attrs, xattr{"Fake", "1"}) })
		m.edit(root, path, "xml-lang-attribute", ct, func(e *xnode) { e.attrs = append(e.attrs, xattr{"xml:lang", "en"}) })
		m.edit(root, path, "xsi-schema-location", ct, func(e *xnode) {
			e.attrs = append(e.attrs,
				xattr{"xmlns:xsi", "http://www.w3.org/2001/XMLSchema-instance"},
				xattr{"xsi:schemaLocation", "urn:example:fake fake.xsd"})
		})
		for kind, raw := range map[string]string{
			"text-in-elements":       "FAKE",
			"nbsp-in-elements":       "\u00a0",
			"whitespace-in-elements": " \n\t ",
			"cr-ref-in-elements":     "&#13;",
			"cdata-blank-in-element": "<![CDATA[ ]]>",
			"comment-pi-in-elements": "<!-- fake --><?fake pi?>",
		} {
			m.edit(root, path, kind, ct, func(e *xnode) { e.raw = raw })
		}
	}
	for i, k := range n.kids {
		if k.particle == nil || k.particle.kind != "element" {
			continue
		}
		where := ct + "/" + k.name
		if i+1 < len(n.kids) && n.kids[i+1].name != k.name && m.once("swap "+where+" "+n.kids[i+1].name) {
			m.edit(root, path, "swap", where+" with "+n.kids[i+1].name, func(e *xnode) { e.kids[i], e.kids[i+1] = e.kids[i+1], e.kids[i] })
		}
		for _, other := range alternatives(n.ct.root, k.name) {
			if !m.once("branches " + where + " " + other.name) {
				continue
			}
			m.g.full, m.g.long, m.g.budget = false, false, infinite
			second := m.g.element(other.name, other.typeName, 1)
			m.edit(root, path, "both-choice-branches", where+" and "+other.name, func(e *xnode) { e.kids = slices.Insert(e.kids, i+1, second) })
		}
		if !m.once("child " + where) {
			continue
		}
		copies := func(e *xnode, count int) {
			for range count {
				e.kids = slices.Insert(e.kids, i, e.kids[i].clone())
			}
		}
		m.edit(root, path, "delete", where, func(e *xnode) { e.kids = slices.Delete(e.kids, i, i+1) })
		m.edit(root, path, "duplicate", where, func(e *xnode) { copies(e, 1) })
		if high := k.particle.max; high > 1 {
			m.edit(root, path, "occurs-at-max", where, func(e *xnode) { copies(e, high-1) })
			m.edit(root, path, "occurs-over-max", where, func(e *xnode) { copies(e, high) })
		}
		m.edit(root, path, "wrong-namespace", where, func(e *xnode) { renamespace(e.kids[i], n.ns, foreignNS) })
		m.edit(root, path, "no-namespace", where, func(e *xnode) { renamespace(e.kids[i], n.ns, "") })
		m.edit(root, path, "renamed", where, func(e *xnode) { e.kids[i].name = "FakeRenamed" })
		if len(n.kids) > 1 {
			m.edit(root, path, "moved-to-end", where, func(e *xnode) {
				c := e.kids[i]
				e.kids = append(slices.Delete(e.kids, i, i+1), c)
			})
			m.edit(root, path, "moved-to-start", where, func(e *xnode) {
				c := e.kids[i]
				e.kids = slices.Insert(slices.Delete(e.kids, i, i+1), 0, c)
			})
		}
	}
}

// alternatives returns the elements that share a choice with the named one.
func alternatives(p *particle, name string) []*particle {
	var out []*particle
	if p.kind == "choice" && slices.ContainsFunc(p.kids, func(k *particle) bool { return k.kind == "element" && k.name == name }) {
		for _, k := range p.kids {
			if k.kind == "element" && k.name != name {
				out = append(out, k)
			}
		}
	}
	for _, k := range p.kids {
		out = append(out, alternatives(k, name)...)
	}
	return out
}

func (m *mutator) attributes(root, n *xnode, path []int) {
	ct := n.ct.name
	if !m.once("attrs " + ct) {
		return
	}
	m.edit(root, path, "extra-attribute", ct, func(e *xnode) { e.attrs = append(e.attrs, xattr{"Fake", "1"}) })
	for i, a := range n.attrs {
		where := ct + "/@" + a.name
		m.edit(root, path, "missing-attribute", where, func(e *xnode) { e.attrs = slices.Delete(e.attrs, i, i+1) })
		m.edit(root, path, "qualified-attribute", where, func(e *xnode) {
			e.attrs[i].name = "f:" + a.name
			e.attrs = append(e.attrs, xattr{"xmlns:f", n.ns})
		})
		for _, decl := range n.ct.attrs {
			if decl.name != a.name {
				continue
			}
			for _, v := range []string{"", " ", "XX", "XXXX", "xxx", " XXX", "XXX ", "XXX\n", "X X", "123", "ÄÖÜ"} {
				c := root.clone()
				c.at(path).attrs[i].value = v
				m.docs = append(m.docs, doc{
					label: fmt.Sprintf("attribute-value %s = %q", where, v),
					kind:  "attribute-value", value: v, prim: decl.typ.prim, xml: c.xml(),
				})
			}
		}
	}
}

func (m *mutator) wildcard(root, n *xnode, path []int) {
	where := "xs:any " + n.particle.wildNS
	if !m.once("any " + n.particle.wildNS + fmt.Sprint(path)) {
		return
	}
	i := path[len(path)-1]
	parent := path[:len(path)-1]
	with := func(kind string, c *xnode) {
		m.edit(root, parent, kind, where, func(e *xnode) { e.kids[i] = c })
	}
	with("any-other-namespace", &xnode{name: "Other", ns: foreignNS + ":other"})
	with("any-no-namespace", &xnode{name: "Other", ns: ""})
	with("any-undeclared-local", &xnode{name: "Other", ns: root.ns, text: "FAKE"})
	with("any-invalid-document", &xnode{name: root.name, ns: root.ns, kids: []*xnode{{name: "FakeUnknown", ns: root.ns}}})
	valid := root.clone()
	with("any-valid-document", valid)
	with("any-nested-invalid-document", &xnode{name: "Other", ns: foreignNS, kids: []*xnode{{name: root.name, ns: root.ns, text: "FAKE"}}})
	with("any-mixed-content", &xnode{name: "Other", ns: foreignNS, raw: `a<b at="1">c</b>d`})
	m.edit(root, parent, "any-missing", where, func(e *xnode) { e.kids = slices.Delete(e.kids, i, i+1) })
	m.edit(root, parent, "any-twice", where, func(e *xnode) { e.kids = append(e.kids, e.kids[i].clone()) })
	m.edit(root, parent, "any-text", where, func(e *xnode) { e.raw = "FAKE" })
}

func (m *mutator) values(root, n *xnode, path []int) {
	t := n.simple
	where := t.name + " (" + n.name + ")"
	if !m.once("type " + t.name) {
		return
	}
	add := func(kind, v, raw string) {
		c := root.clone()
		e := c.at(path)
		e.text, e.raw = v, raw
		shown := v
		if raw != "" {
			shown = raw
		}
		if len(shown) > 60 {
			shown = fmt.Sprintf("%s...(%d bytes)", shown[:40], len(shown))
		}
		m.docs = append(m.docs, doc{
			label: fmt.Sprintf("%s %s = %q", kind, where, shown),
			kind:  kind, value: v, prim: t.prim, xml: c.xml(),
		})
	}
	valid := n.text
	for _, v := range []string{"", " ", " " + valid, valid + " ", "\n" + valid + "\n", "\t" + valid, valid + "\r"} {
		add("value-whitespace", v, "")
	}
	add("value-cdata", valid, "<![CDATA["+valid+"]]>")
	add("value-char-ref", valid, charRefs(valid))
	add("value-comment", valid, "<!-- fake -->"+textEscaper.Replace(valid)+"<?fake pi?>")
	add("value-child-element", valid, textEscaper.Replace(valid)+"<FakeChild/>")
	add("value-garbage", "~fake value~", "")
	if len(t.enum) > 0 {
		for _, v := range []string{"FAKE", strings.ToLower(t.enum[0]), strings.ToUpper(t.enum[0]), t.enum[0] + "X", t.enum[0][1:]} {
			add("bad-enum", v, "")
		}
		for _, v := range t.enum[1:min(len(t.enum), 12)] {
			add("enum-value", v, "")
		}
	}
	for kind, values := range lexicalCases(t, valid) {
		for _, v := range values {
			add(kind, v, "")
		}
	}
}

func charRefs(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteString("&#" + strconv.Itoa(int(r)) + ";")
	}
	return b.String()
}

var zones = []string{"", "Z", "+00:00", "-00:00", "+13:59", "+14:00", "-14:00", "+14:01", "+15:00", "+00:60", "+1:00", "+0100", "z"}

var years = []string{"0000", "0001", "-0001", "12000", "02000", "200", "+2000", "-0000"}

var dates = []string{
	"2024-02-29", "2023-02-29", "1900-02-29", "2000-02-29", "2100-02-29", "2024-04-31", "2024-04-30",
	"2024-13-01", "2024-00-10", "2024-01-00", "2024-01-32", "2024-1-01", "2024-01-1", "24-01-01",
	"2024/01/01", "20240101",
}

var clocks = []string{
	"00:00:00", "23:59:59", "24:00:00", "24:00:00.000", "24:00:01", "24:01:00", "25:00:00", "23:60:00",
	"23:59:60", "12:00", "12:00:00.", "12:00:00.5", "12:00:00.123456789012345", "1:00:00", "12-00-00",
}

var decimals = []string{
	"abc", "1,0", "1.2.3", "5.", ".5", "+1", "-1", "-0", "-0.0", "+0", ".", "+", "-", "1e2", "1E2", "NaN",
	"INF", "0x1", "1 2", " 1 ", "\n1\n", "001.000", "000000000000000000000000001", "1.000000000000000000000000000",
	"0.00000000000000000000001", "-0.00001", "--1", "+-1", "\u0661", "1_000", "\u00a01",
}

func lexicalCases(t *genSimple, valid string) map[string][]string {
	out := map[string][]string{}
	add := func(kind string, v ...string) { out[kind] = append(out[kind], v...) }
	switch t.prim {
	case "boolean":
		add("bad-boolean", "true", "false", "1", "0", "TRUE", "True", "yes", "tr ue", "2", "00", " false ")
	case "decimal":
		add("bad-decimal", decimals...)
		if t.total > 0 {
			nines := func(n int) string { return strings.Repeat("9", n) }
			add("digits", nines(t.total), nines(t.total+1), "0."+nines(t.total), "0."+nines(t.total+1),
				"0."+strings.Repeat("0", t.total)+"1", "-"+nines(t.total), "000"+nines(t.total))
			if f := t.fraction; f >= 0 {
				add("digits", "1."+nines(f), "1."+nines(f+1), "1."+nines(f)+"000",
					nines(t.total-f)+"."+nines(f), nines(t.total-f+1)+"."+nines(f), "0."+strings.Repeat("0", f)+"1")
			}
		}
	case "date":
		for _, d := range dates {
			add("bad-date", d)
		}
		for _, z := range zones {
			add("bad-date", "2000-01-01"+z)
		}
		for _, y := range years {
			add("bad-date", y+"-01-01")
		}
		add("bad-date", "2000-01-01T00:00:00", " 2000-01-01 ", "2000-01 -01")
	case "dateTime":
		for _, d := range dates {
			add("bad-datetime", d+"T00:00:00")
		}
		for _, c := range clocks {
			add("bad-datetime", "2000-01-01T"+c)
		}
		for _, z := range zones {
			add("bad-datetime", "2000-01-01T00:00:00"+z)
		}
		for _, y := range years {
			add("bad-datetime", y+"-01-01T00:00:00")
		}
		add("bad-datetime", "2000-01-01", "2000-01-01 00:00:00", "2000-01-01t00:00:00", "2000-12-31T24:00:00", " 2000-01-01T00:00:00Z ")
	case "time":
		for _, c := range clocks {
			add("bad-time", c)
		}
		for _, z := range zones {
			add("bad-time", "00:00:00"+z)
		}
	case "gYear":
		add("bad-gyear", years...)
		for _, z := range zones {
			add("bad-gyear", "2000"+z)
		}
		add("bad-gyear", "2000-01", " 2000 ")
	case "gYearMonth":
		for _, y := range years {
			add("bad-gyearmonth", y+"-01")
		}
		for _, z := range zones {
			add("bad-gyearmonth", "2000-01"+z)
		}
		add("bad-gyearmonth", "2000-00", "2000-13", "2000-1", "2000", "2000-01-01", " 2000-01 ")
	case "base64Binary":
		add("base64", "AA==", "AAA=", "AAAA", "AB==", "AAB=", "A", "AAA", "=AAA", "A===", "AAAA====", "AA = =",
			"A A A A", "AA  AA", " AAAA ", "AAAA\nAAAA", "!!!!", "AA=A", "AA-_", "====")
		// Lengths count octets. Values near a 2 MiB document are not generated.
		if t.maxLen >= 0 && t.maxLen < 1<<20 {
			for _, size := range []int{t.maxLen, t.maxLen + 1} {
				v := strings.Repeat("AAAA", size/3)
				v += []string{"", "AA==", "AAA="}[size%3]
				add("base64-length", v)
			}
		}
	case "string":
		stringCases(t, valid, add)
	}
	return out
}

func stringCases(t *genSimple, valid string, add func(string, ...string)) {
	units := []string{"A", "é", "€", "𝔘", "e\u0301"}
	if t.maxLen >= 0 && t.maxLen < 1<<20 {
		for _, u := range units {
			add("length-at-max", fill(u, t.maxLen))
			add("over-long", fill(u, t.maxLen+1))
		}
		add("over-long", fill("A", t.maxLen)+" ", " "+fill("A", t.maxLen), fill("A", t.maxLen)+"\n")
	}
	if t.minLen > 0 {
		add("length-near-min", fill("A", t.minLen), fill("A", t.minLen-1), fill(" ", t.minLen))
	}
	if len(t.patterns) == 0 {
		add("string-content", "a\tb", "a\nb", "a\r\nb", "&<>\"'", "é€𝔘")
		return
	}
	runes := []rune(valid)
	add("bad-pattern", valid+"X", valid+"0", valid+"-", valid+valid, string(runes[1:]), string(runes[:len(runes)-1]),
		strings.ToLower(valid), strings.ToUpper(valid), "_"+string(runes[1:]), "é"+string(runes[1:]),
		"\u0661"+string(runes[1:]), "\uff21"+string(runes[1:]), string(runes[:len(runes)-1])+"\n",
		string(runes[:len(runes)-1])+"+", "+"+valid)
	// The same length with each position replaced by a letter, then a digit.
	for i := range min(len(runes), 40) {
		for _, r := range "Aa0 " {
			v := slices.Clone(runes)
			v[i] = r
			add("bad-pattern", string(v))
		}
	}
}
