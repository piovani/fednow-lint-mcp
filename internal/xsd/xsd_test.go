package xsd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/piovani/fednow-lint-mcp/internal/xmltree"
)

func wrap(body string) string {
	return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns="urn:t" targetNamespace="urn:t" elementFormDefault="qualified">` +
		body + `</xs:schema>`
}

func load(t *testing.T, body string) *Schema {
	t.Helper()
	s, err := Load(strings.NewReader(wrap(body)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return s
}

func validate(t *testing.T, s *Schema, doc string) []Violation {
	t.Helper()
	n, err := xmltree.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse(%s): %v", doc, err)
	}
	return s.Validate(n)
}

func codes(v []Violation) []string {
	var out []string
	for _, x := range v {
		out = append(out, x.Code)
	}
	return out
}

const (
	exitValid        = 0
	exitInvalid      = 3
	exitInvalidOther = 4
)

// xmllint reports libxml2's verdict. Any outcome other than valid or invalid
// (broken schema, broken document) fails the test.
func xmllint(t *testing.T, schema, doc string) bool {
	t.Helper()
	const bin = "/usr/bin/xmllint"
	if _, err := os.Stat(bin); err != nil {
		t.Skip("xmllint not available")
	}
	dir := t.TempDir()
	sp, dp := filepath.Join(dir, "s.xsd"), filepath.Join(dir, "d.xml")
	if err := os.WriteFile(sp, []byte(schema), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dp, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "--noout", "--schema", sp, dp).CombinedOutput()
	code := exitValid
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if code != exitValid && code != exitInvalid && code != exitInvalidOther {
		t.Fatalf("xmllint exit %d: %s", code, out)
	}
	return code == exitValid
}

const msgSchema = `
<xs:annotation><xs:documentation>test <b>schema</b></xs:documentation></xs:annotation>
<xs:element name="Document" type="Doc"/>
<xs:complexType name="Doc"><xs:sequence>
  <xs:element name="Id" type="Max5"/>
  <xs:element name="Amt" type="Amount" minOccurs="0"/>
  <xs:element name="Tx" type="Tx" maxOccurs="unbounded"/>
  <xs:element name="Sup" type="Env" minOccurs="0"/>
</xs:sequence></xs:complexType>
<xs:complexType name="Tx"><xs:choice>
  <xs:element name="A" type="Code"/>
  <xs:sequence><xs:element name="B" type="xs:boolean"/><xs:element name="C" type="Max5" minOccurs="0"/></xs:sequence>
</xs:choice></xs:complexType>
<xs:complexType name="Amount"><xs:simpleContent><xs:extension base="Dec">
  <xs:attribute name="Ccy" type="Ccy" use="required"/>
  <xs:attribute name="N" type="xs:string"/>
</xs:extension></xs:simpleContent></xs:complexType>
<xs:complexType name="Env"><xs:sequence><xs:any namespace="##any" processContents="lax"/></xs:sequence></xs:complexType>
<xs:simpleType name="Max5"><xs:restriction base="xs:string"><xs:minLength value="1"/><xs:maxLength value="5"/></xs:restriction></xs:simpleType>
<xs:simpleType name="Ccy"><xs:restriction base="xs:string"><xs:pattern value="[A-Z]{3}"/></xs:restriction></xs:simpleType>
<xs:simpleType name="Code"><xs:restriction base="xs:string"><xs:enumeration value="X"/><xs:enumeration value="Y"/></xs:restriction></xs:simpleType>
<xs:simpleType name="Dec"><xs:restriction base="xs:decimal"><xs:totalDigits value="6"/><xs:fractionDigits value="2"/><xs:minInclusive value="0"/></xs:restriction></xs:simpleType>
`

func msg(inner string) string { return `<Document xmlns="urn:t">` + inner + `</Document>` }

func TestMessages(t *testing.T) {
	s := load(t, msgSchema)
	if s.Namespace() != "urn:t" {
		t.Errorf("namespace = %q", s.Namespace())
	}
	const ok = `<Id>1</Id><Tx><A>X</A></Tx>`
	cases := []struct {
		name, doc string
		want      []string
	}{
		{"minimal", msg(ok), nil},
		{"full", msg(`<Id>ab</Id><Amt Ccy="USD" N="">1.50</Amt><Tx><B>1</B><C>c</C></Tx><Tx><A>Y</A></Tx><Sup><z xmlns="urn:o"><q/></z></Sup>`), nil},
		{"xsi location", `<Document xmlns="urn:t" xmlns:i="http://www.w3.org/2001/XMLSchema-instance" i:schemaLocation="urn:t a.xsd">` + ok + `</Document>`, nil},
		{"missing at end", msg(`<Id>1</Id>`), []string{CodeMissingElement}},
		{"missing first", msg(`<Tx><A>X</A></Tx>`), []string{CodeUnexpectedElement}},
		{"unknown", msg(ok + `<Nope/>`), []string{CodeUnexpectedElement}},
		{"both choices", msg(`<Id>1</Id><Tx><A>X</A><B>true</B></Tx>`), []string{CodeUnexpectedElement}},
		{"wrong ns child", msg(`<Id xmlns="urn:o">1</Id><Tx><A>X</A></Tx>`), []string{CodeUnexpectedElement}},
		{"wrong ns root", `<Document xmlns="urn:o"/>`, []string{CodeUnexpectedElement}},
		{"bad value", msg(`<Id>123456</Id><Tx><A>Z</A></Tx>`), []string{CodeInvalidValue, CodeInvalidValue}},
		{"missing attr", msg(`<Id>1</Id><Amt>1</Amt><Tx><A>X</A></Tx>`), []string{CodeMissingAttribute}},
		{"extra attr", msg(`<Id q="1">1</Id><Tx><A>X</A></Tx>`), []string{CodeUnexpectedAttribute}},
		{"bad attr", msg(`<Id>1</Id><Amt Ccy="usd">-1</Amt><Tx><A>X</A></Tx>`), []string{CodeInvalidValue, CodeInvalidValue}},
		{"text", msg(ok + `hello`), []string{CodeUnexpectedText}},
		{"element in simple", msg(`<Id><x/></Id><Tx><A>X</A></Tx>`), []string{CodeUnexpectedElement}},
		{"lax validates known", msg(ok + `<Sup><Document><Id/></Document></Sup>`), []string{CodeMissingElement, CodeInvalidValue}},
		{"any needs one", msg(ok + `<Sup/>`), []string{CodeMissingElement}},
		{"continues after error", msg(`<Nope/><Id>123456</Id><Tx><A>X</A></Tx>`), []string{CodeUnexpectedElement, CodeInvalidValue}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := validate(t, s, c.doc)
			if !slices.Equal(codes(got), c.want) {
				t.Errorf("got %+v, want %v", got, c.want)
			}
			if oracle := xmllint(t, wrap(msgSchema), c.doc); oracle != (len(c.want) == 0) {
				t.Errorf("xmllint valid=%v disagrees", oracle)
			}
		})
	}
	for _, attr := range []string{`i:type="Doc"`, `i:nil="true"`} {
		doc := `<Document xmlns="urn:t" xmlns:i="http://www.w3.org/2001/XMLSchema-instance" ` + attr + `>` + ok + `</Document>`
		if got := validate(t, s, doc); !slices.Equal(codes(got), []string{CodeUnexpectedAttribute}) {
			t.Errorf("%s: %+v", attr, got)
		}
	}
}

func TestViolationDetails(t *testing.T) {
	s := load(t, msgSchema)
	got := validate(t, s, msg("<Id>SECRET</Id>\n<Amt Ccy=\"SECRET\">SECRET</Amt>\n<Tx><A>X</A></Tx>\n<Tx>SECRET<A>SECRET</A></Tx>\n<SECRET/>"))
	if len(got) != 6 {
		t.Fatalf("got %+v", got)
	}
	want := []Violation{
		{CodeInvalidValue, "/Document/Id", 1, ""},
		{CodeInvalidValue, "/Document/Amt/@Ccy", 2, ""},
		{CodeInvalidValue, "/Document/Amt", 2, ""},
		{CodeUnexpectedText, "/Document/Tx[2]", 4, ""},
		{CodeInvalidValue, "/Document/Tx[2]/A", 4, ""},
		{CodeUnexpectedElement, "/Document/SECRET", 5, ""},
	}
	for _, w := range want {
		i := slices.IndexFunc(got, func(v Violation) bool { return v.Code == w.Code && v.Path == w.Path && v.Line == w.Line })
		if i < 0 {
			t.Errorf("missing %+v in %+v", w, got)
		}
	}
	for _, v := range got {
		if v.Message == "" || strings.Contains(v.Message, "SECRET") {
			t.Errorf("bad message %q", v.Message)
		}
	}
	miss := validate(t, s, msg(`<Id>1</Id>`))
	if len(miss) != 1 || !strings.Contains(miss[0].Message, "Tx") || miss[0].Path != "/Document" {
		t.Errorf("missing = %+v", miss)
	}
}

func TestViolationCap(t *testing.T) {
	s := load(t, msgSchema)
	got := validate(t, s, msg(`<Id>1</Id>`+strings.Repeat(`<Tx><A>bad</A></Tx>`, 500)))
	if len(got) != MaxViolations {
		t.Errorf("len = %d", len(got))
	}
}

func TestConcurrentValidate(t *testing.T) {
	s := load(t, msgSchema)
	n, err := xmltree.Parse([]byte(msg(`<Id>1</Id><Tx><A>X</A></Tx>`)))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if v := s.Validate(n); len(v) != 0 {
				t.Errorf("%+v", v)
			}
		})
	}
	wg.Wait()
}

// Every value is checked against both this engine and xmllint.
func TestValues(t *testing.T) {
	restrict := func(base, facets string) string {
		return `<xs:restriction base="` + base + `">` + facets + `</xs:restriction>`
	}
	pat := func(p string) string { return restrict("xs:string", `<xs:pattern value="`+p+`"/>`) }
	cases := []struct {
		name, typ string
		good, bad []string
		// libxml2 departs from the spec on these values.
		divergent []string
	}{
		{name: "boolean", typ: restrict("xs:boolean", ""), good: []string{"true", "false", "1", "0", " true "}, bad: []string{"", "TRUE", "yes"}},
		{name: "decimal", typ: restrict("xs:decimal", ""), good: []string{"0", "-1.5", "+.5", "5.", " 7\n"}, bad: []string{"", ".", "1e5", "1/3", "1,0", "--1", "NaN", "&#160;1"}},
		{name: "digits", typ: restrict("xs:decimal", `<xs:totalDigits value="5"/><xs:fractionDigits value="2"/>`), good: []string{"999.99", "00012345", "1.50000", "0.01", "0"}, bad: []string{"123456", "0.001", "1234.56"}},
		{name: "incl", typ: restrict("xs:decimal", `<xs:minInclusive value="-1.5"/><xs:maxInclusive value="100000000000000000.000001"/>`), good: []string{"-1.50", "100000000000000000.000001", "-0"}, bad: []string{"-1.51", "100000000000000000.000002"}},
		{name: "excl", typ: restrict("xs:decimal", `<xs:minExclusive value="0"/><xs:maxExclusive value="10"/>`), good: []string{"0.001", "9.999"}, bad: []string{"0", "-0.0", "10", "-1"}},
		{name: "decimal enum", typ: restrict("xs:decimal", `<xs:enumeration value="1.0"/>`), good: []string{"1", "01.00"}, bad: []string{"1.1"}},
		{name: "length", typ: restrict("xs:string", `<xs:length value="3"/>`), good: []string{"abc", "éàü", "   ", "𝔘𝔘𝔘"}, bad: []string{"ab", "abcd", " abc"}},
		{name: "enum keeps space", typ: restrict("xs:string", `<xs:enumeration value="AB"/>`), good: []string{"AB"}, bad: []string{" AB", "AB ", "ab"}},
		{name: "two patterns", typ: restrict("xs:string", `<xs:pattern value="a+"/><xs:pattern value="b+"/>`), good: []string{"aa", "b"}, bad: []string{"ab", "", "xa", "ax"}},
		{name: "iso phone", typ: pat(`\+[0-9]{1,3}-[0-9()+\-]{1,30}`), good: []string{"+1-(20)5-5"}, bad: []string{"1-2", "+1-a"}},
		{name: "anchors literal", typ: pat(`^a$`), good: []string{"^a$"}, bad: []string{"a"}},
		{name: "dot", typ: pat(`a.c`), good: []string{"abc", "a c", "a.c"}, bad: []string{"a&#10;c", "a&#13;c", "ac"}},
		{name: "unicode digit", typ: pat(`\d\D`), good: []string{"1a", "١a"}, bad: []string{"a1", "11"}},
		{name: "word", typ: pat(`\w+`), good: []string{"abé1", "+"}, bad: []string{"a-b", "a b", "a_b"}},
		{name: "nonword", typ: pat(`\W[\W]`), good: []string{"- "}, bad: []string{"a ", " a"}},
		{name: "space", typ: pat(`\S[\s]\s[\S]`), good: []string{"a  b"}, bad: []string{"a&#160; b"}},
		{name: "class", typ: pat(`[^a-c\d\]]+[-x]?`), good: []string{"zz-", "yx"}, bad: []string{"a", "1", "]"}},
		{name: "category", typ: pat(`\p{Lu}\P{L}[\p{Nd}]{2,}(ab|cd)*`), good: []string{"A-12", "Z 123abcdab"}, bad: []string{"a-12", "AA12", "A-1"}},
		{name: "escapes", typ: pat(`\.\?\*\+\(\)\{\}\[\]\^\|\\#&amp;/`), good: []string{`.?*+(){}[]^|\#&amp;/`}, bad: []string{"x"}},
		{name: "base then derived", typ: restrict("Base", `<xs:pattern value=".*b"/>`), good: []string{"ab"}, bad: []string{"b", "xb", "a"}},
		{name: "base64", typ: restrict("xs:base64Binary", ""), good: []string{"", "QQ==", "QUI=", "QUJD", "QU JD"}, bad: []string{"Q", "QR==", "QUJ=", "Q===", "****"}, divergent: []string{"****"}},
		{name: "base64 octets", typ: restrict("xs:base64Binary", `<xs:minLength value="2"/><xs:maxLength value="3"/>`), good: []string{"QUI=", "QUJD"}, bad: []string{"QQ==", "QUJDRA=="}},
		{name: "date", typ: restrict("xs:date", ""), good: []string{"2024-02-29", "2000-02-29", "2024-12-31Z", "2024-01-01+14:00", "2024-01-01-03:30", " 2024-01-01 "}, bad: []string{"2023-02-29", "1900-02-29", "2024-13-01", "2024-00-01", "2024-1-01", "24-01-01", "0000-01-01", "02024-01-01", "2024-01-01+14:01", "2024-01-01T00:00:00"}, divergent: []string{" 2024-01-01 "}},
		{name: "dateTime", typ: restrict("xs:dateTime", ""), good: []string{"2024-01-01T00:00:00", "2024-01-01T23:59:59.123456789Z", "2024-01-01T24:00:00", "2024-01-01T12:00:00-05:00"}, bad: []string{"2024-01-01", "2024-01-01 00:00:00", "2024-01-01T25:00:00", "2024-01-01T24:00:01", "2024-01-01T00:60:00", "2024-01-01T00:00:60", "2024-01-01T00:00"}},
		{name: "time", typ: restrict("xs:time", ""), good: []string{"00:00:00", "13:20:30.5+01:00"}, bad: []string{"1:00:00", "00:00:00.", "24:01:00"}},
		{name: "gYear", typ: restrict("xs:gYear", ""), good: []string{"2024", "2024Z", "12024"}, bad: []string{"24", "2024-01"}},
		{name: "gYearMonth", typ: restrict("xs:gYearMonth", ""), good: []string{"2024-01", "2024-12+01:00"}, bad: []string{"2024-13", "2024"}},
		{name: "gMonth", typ: restrict("xs:gMonth", ""), good: []string{"--01", "--12Z"}, bad: []string{"--13", "01", "--1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := `<xs:element name="V" type="T"/><xs:simpleType name="T">` + c.typ + `</xs:simpleType>`
			if strings.Contains(c.typ, `"Base"`) {
				body += `<xs:simpleType name="Base">` + restrict("xs:string", `<xs:pattern value="a.*"/>`) + `</xs:simpleType>`
			}
			s := load(t, body)
			check := func(v string, want bool) {
				doc := `<V xmlns="urn:t">` + v + `</V>`
				if got := validate(t, s, doc); (len(got) == 0) != want {
					t.Errorf("%q: got %+v, want valid=%v", v, got, want)
				}
				if !slices.Contains(c.divergent, v) && xmllint(t, wrap(body), doc) != want {
					t.Errorf("%q: xmllint disagrees with want=%v", v, want)
				}
			}
			for _, v := range c.good {
				check(v, true)
			}
			for _, v := range c.bad {
				check(v, false)
			}
		})
	}
}

// Content models are compared exhaustively with xmllint over short child lists.
func TestContentModels(t *testing.T) {
	el := func(n, occ string) string { return `<xs:element name="` + n + `" type="xs:string" ` + occ + `/>` }
	const many = `maxOccurs="unbounded"`
	models := map[string]string{
		"optional":        `<xs:sequence>` + el("a", `minOccurs="0"`) + el("b", "") + `</xs:sequence>`,
		"counted":         `<xs:sequence>` + el("a", `minOccurs="2" maxOccurs="3"`) + el("b", `minOccurs="0"`) + `</xs:sequence>`,
		"repeated choice": `<xs:choice minOccurs="0" ` + many + `>` + el("a", "") + el("b", "") + `</xs:choice>`,
		"nested counts":   `<xs:sequence minOccurs="2" maxOccurs="2">` + el("a", `maxOccurs="2"`) + `</xs:sequence>`,
		"nested choice":   `<xs:sequence>` + el("a", "") + `<xs:choice minOccurs="0" maxOccurs="2">` + el("b", "") + `<xs:sequence>` + el("c", "") + el("a", "") + `</xs:sequence></xs:choice></xs:sequence>`,
		"nullable loop":   `<xs:sequence minOccurs="0" ` + many + `><xs:sequence>` + el("a", `minOccurs="0" `+many) + `</xs:sequence></xs:sequence>`,
		"empty":           `<xs:sequence/>`,
		"zero":            `<xs:sequence>` + el("a", `minOccurs="0" maxOccurs="0"`) + el("b", "") + `</xs:sequence>`,
		"other":           `<xs:sequence>` + el("a", "") + `<xs:any namespace="##other" processContents="skip" minOccurs="0"/></xs:sequence>`,
	}
	wild := func(ns string) string {
		return `<xs:sequence>` + el("a", "") + `<xs:any namespace="` + ns + `" processContents="skip" minOccurs="0" maxOccurs="2"/></xs:sequence>`
	}
	models["one namespace"] = wild("urn:o")
	models["namespace list"] = wild("##local urn:o")
	models["target only"] = `<xs:sequence><xs:any namespace="##targetNamespace" processContents="skip"/></xs:sequence>`
	children := []string{"<a/>", "<b/>", "<c/>", `<o xmlns="urn:o"/>`, `<n xmlns=""/>`}
	for name, m := range models {
		t.Run(name, func(t *testing.T) {
			body := `<xs:element name="R" type="T"/><xs:complexType name="T">` + m + `</xs:complexType>`
			s := load(t, body)
			seqs := []string{""}
			last := seqs
			for range 4 {
				var next []string
				for _, p := range last {
					for _, c := range children {
						next = append(next, p+c)
					}
				}
				seqs, last = append(seqs, next...), next
			}
			// One xmllint run per document is slow; sample the longest ones.
			for i, q := range seqs {
				doc := `<R xmlns="urn:t">` + q + `</R>`
				got := len(validate(t, s, doc)) == 0
				if (i < 31 || got || i%13 == 0) && xmllint(t, wrap(body), doc) != got {
					t.Errorf("%s: we say valid=%v, xmllint disagrees", q, got)
				}
			}
		})
	}
}

func TestHostileContent(t *testing.T) {
	s := load(t, `<xs:element name="R" type="T"/><xs:complexType name="T"><xs:sequence maxOccurs="unbounded">
	<xs:element name="a" type="xs:string" minOccurs="0" maxOccurs="200"/>
	<xs:element name="b" type="xs:string" minOccurs="0" maxOccurs="unbounded"/></xs:sequence></xs:complexType>`)
	got := validate(t, s, `<R xmlns="urn:t">`+strings.Repeat("<a/>", 20_000)+`<z/></R>`)
	// The go test timeout catches a blow-up; wall-clock limits flake under -race.
	if len(got) != 1 {
		t.Errorf("%d violations", len(got))
	}
}

func TestLoadRejects(t *testing.T) {
	ct := func(s string) string { return `<xs:complexType name="T">` + s + `</xs:complexType>` }
	seq := func(s string) string { return ct(`<xs:sequence>` + s + `</xs:sequence>`) }
	st := func(base, f string) string {
		return `<xs:simpleType name="S"><xs:restriction base="` + base + `">` + f + `</xs:restriction></xs:simpleType>`
	}
	pat := func(p string) string { return st("xs:string", `<xs:pattern value="`+p+`"/>`) }
	a := `<xs:element name="a" type="xs:string"/>`
	// body -> text the error must contain
	cases := map[string]string{
		`<xs:import namespace="u"/>`:                                                     "import",
		`<xs:include schemaLocation="u"/>`:                                               "include",
		`<xs:group name="g"/>`:                                                           "group",
		`<xs:element name="e"/>`:                                                         "type",
		`<xs:element name="e" type="xs:string" nillable="true"/>`:                        "nillable",
		`<xs:element name="e" type="xs:string" default="x"/>`:                            "default",
		`<xs:element name="e" type="Nope"/>`:                                             "Nope",
		`<xs:element name="e" type="xs:token"/>`:                                         "token",
		`<xs:element name="e" type="q:x"/>`:                                              "prefix",
		`<xs:element name="e" type="xs:string"><xs:key name="k"/></xs:element>`:          "key",
		`<xs:element name="e" type="xs:string"/><xs:element name="e" type="xs:string"/>`: "duplicate",
		ct(`<xs:all/>`):                                                      "all",
		ct(`<xs:complexContent/>`):                                           "complexContent",
		ct(`<xs:attribute name="x" type="xs:string"/>`):                      "attribute",
		ct(`<xs:sequence/><xs:sequence/>`):                                   "sequence",
		`<xs:complexType name="T" mixed="true"/>`:                            "mixed",
		seq(`<xs:element ref="a"/>`):                                         "ref",
		seq(`<xs:element name="a" type="xs:string" form="unqualified"/>`):    "form",
		seq(`<xs:element name="a" type="xs:string" minOccurs="2"/>`):         "maxOccurs",
		seq(`<xs:element name="a" type="xs:string" minOccurs="-1"/>`):        "minOccurs",
		seq(`<xs:element name="a" type="xs:string" maxOccurs="100000000"/>`): "too large",
		seq(`<xs:sequence minOccurs="100000000" maxOccurs="100000000"/>`):    "too large",
		seq(`text`): "text",
		seq(a + `<xs:element name="a" type="xs:boolean"/>`): "ambiguous",
		seq(a + `<xs:any processContents="skip"/>`):         "ambiguous",
		seq(`<xs:any/>`): "processContents",
		seq(`<xs:any processContents="lax" namespace="##nope"/>`):                                                                                           "namespace",
		seq(`<xs:any processContents="lax" namespace=" "/>`):                                                                                                "namespace",
		seq(a + `<xs:any processContents="lax" namespace="##targetNamespace"/>`):                                                                            "ambiguous",
		ct(`<xs:simpleContent><xs:restriction base="xs:string"/></xs:simpleContent>`):                                                                       "restriction",
		ct(`<xs:simpleContent><xs:extension base="xs:string"><xs:attribute name="x" type="xs:string" use="prohibited"/></xs:extension></xs:simpleContent>`): "prohibited",
		ct(`<xs:simpleContent><xs:extension base="xs:string"><xs:anyAttribute/></xs:extension></xs:simpleContent>`):                                         "anyAttribute",
		`<xs:simpleType name="S"><xs:list itemType="xs:string"/></xs:simpleType>`:                                                                           "list",
		`<xs:simpleType name="S"><xs:union/></xs:simpleType>`:                                                                                               "union",
		st("S", ""): "circular",
		st("xs:string", `<xs:whiteSpace value="collapse"/>`):      "whiteSpace",
		st("xs:string", `<xs:totalDigits value="1"/>`):            "totalDigits",
		st("xs:date", `<xs:minInclusive value="2020-01-01"/>`):    "minInclusive",
		st("xs:boolean", `<xs:enumeration value="true"/>`):        "enumeration",
		st("xs:decimal", `<xs:length value="1"/>`):                "length",
		st("xs:decimal", `<xs:enumeration value="x"/>`):           "enumeration",
		st("xs:decimal", `<xs:maxInclusive value="x"/>`):          "maxInclusive",
		st("xs:string", `<xs:maxLength value="-1"/>`):             "maxLength",
		st("xs:string", `<xs:maxLength value="1" fixed="true"/>`): "fixed",
		pat(`\i`): `\i`, pat(`\c`): `\c`, pat(`[a-z-[aeiou]]`): "subtraction", pat(`\p{IsBasicLatin}`): "IsBasicLatin",
		pat(`(?i)a`): "pattern", pat(`a*?`): "pattern", pat(`\b`): `\b`, pat(`[[:alpha:]]`): "pattern",
		pat(`a{2000}`): "pattern", pat(`(a`): "pattern", pat(`a)`): "pattern", pat(`[z-a]`): "pattern",
		pat(`[]`): "pattern", pat(`}`): "pattern", pat(`a{,2}`): "pattern", pat(`\$`): `\$`,
		`<xs:simpleType name="X"><xs:restriction base="xs:string"/></xs:simpleType>` + `<xs:complexType name="X"/>`: "duplicate",
	}
	for body, want := range cases {
		s, err := Load(strings.NewReader(wrap(body)))
		if err == nil || s != nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
	docs := map[string]string{
		"<a/>": "schema",
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" elementFormDefault="qualified"/>`:                                         "targetNamespace",
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="u"/>`:                                                    "elementFormDefault",
		`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="u" elementFormDefault="qualified" blockDefault="#all"/>`: "blockDefault",
		"<a>": "line",
		"<a>" + strings.Repeat(" ", xmltree.MaxBytes) + "</a>": "large",
	}
	for doc, want := range docs {
		if _, err := Load(strings.NewReader(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}
