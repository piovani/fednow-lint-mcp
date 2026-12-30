package xmltree

import (
	"encoding/xml"
	"errors"
	"strings"
	"testing"
)

func TestParseTree(t *testing.T) {
	in := "\ufeff<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- c -->\n" +
		"<a xmlns=\"urn:x\" xmlns:p=\"urn:p\" k=\"1\" p:k=\"2\">\n  <b>he<!-- c -->l<![CDATA[<lo>]]></b>\n  <p:c\n    z=\"&amp;\"/>\n  <d xmlns=\"\"/>\n</a>\n"
	root, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if root.Name != (xml.Name{Space: "urn:x", Local: "a"}) || root.Line != 3 || len(root.Children) != 3 {
		t.Fatalf("root = %+v", root)
	}
	wantAttr := []xml.Attr{
		{Name: xml.Name{Local: "xmlns"}, Value: "urn:x"},
		{Name: xml.Name{Space: "xmlns", Local: "p"}, Value: "urn:p"},
		{Name: xml.Name{Local: "k"}, Value: "1"},
		{Name: xml.Name{Space: "urn:p", Local: "k"}, Value: "2"},
	}
	if len(root.Attr) != len(wantAttr) {
		t.Fatalf("attrs = %v", root.Attr)
	}
	for i, a := range wantAttr {
		if root.Attr[i] != a {
			t.Errorf("attr %d = %v, want %v", i, root.Attr[i], a)
		}
	}
	b, c, d := root.Children[0], root.Children[1], root.Children[2]
	if b.Text != "hel<lo>" || b.Line != 4 || b.Name.Space != "urn:x" {
		t.Errorf("b = %+v", b)
	}
	if c.Line != 5 || c.Name != (xml.Name{Space: "urn:p", Local: "c"}) || c.Attr[0].Value != "&" {
		t.Errorf("c = %+v", c)
	}
	if d.Name.Space != "" {
		t.Errorf("d namespace = %q", d.Name.Space)
	}
}

func TestParseErrors(t *testing.T) {
	const secret = "SECRET123"
	cases := map[string]string{
		"empty":                  "",
		"only comment":           "<!-- x -->",
		"doctype":                "<!DOCTYPE a [<!ENTITY e \"x\">]><a>&e;</a>",
		"doctype inside":         "<a><!DOCTYPE a></a>",
		"two roots":              "<a/><b/>",
		"text before":            "x<a/>",
		"text after":             "<a/>" + secret,
		"cdata outside":          "<a/><![CDATA[ ]]>",
		"charref outside":        "<a/>&#32;",
		"unclosed":               "<a><b></b>",
		"mismatch":               "<a><" + secret + "></a></a>",
		"mismatch prefix":        "<p:a xmlns:p=\"u\" xmlns:q=\"u\"></q:a>",
		"stray end":              "</a>",
		"undeclared element":     "<p:a/>",
		"undeclared attribute":   "<a p:x=\"1\"/>",
		"prefix out of scope":    "<a><b xmlns:p=\"u\"/><p:c/></a>",
		"duplicate attr":         "<a x=\"1\" x=\"2\"/>",
		"duplicate expanded":     "<a xmlns:p=\"u\" xmlns:q=\"u\" p:x=\"1\" q:x=\"2\"/>",
		"duplicate default decl": "<a xmlns=\"u\" xmlns=\"v\"/>",
		"duplicate prefix decl":  "<a xmlns:p=\"u\" xmlns:p=\"v\"/>",
		"empty prefix binding":   "<a xmlns:p=\"\"/>",
		"declare xmlns":          "<a xmlns:xmlns=\"u\"/>",
		"rebind xml":             "<a xmlns:xml=\"u\"/>",
		"bind xml uri":           "<a xmlns:p=\"http://www.w3.org/XML/1998/namespace\"/>",
		"bind xmlns uri":         "<a xmlns=\"http://www.w3.org/2000/xmlns/\"/>",
		"xmlns element":          "<xmlns:a/>",
		"leading colon":          "<:a/>",
		"trailing colon":         "<a:/>",
		"digit local":            "<p:1a xmlns:p=\"u\"/>",
		"unknown entity":         "<a>&" + secret + ";</a>",
		"bad encoding":           "<?xml version=\"1.0\" encoding=\"" + secret + "\"?><a/>",
		"late xml decl":          "<a><?xml version=\"1.0\"?></a>",
		"spaced xml decl":        " <?xml version=\"1.0\"?><a/>",
		"invalid utf8":           "<a><!--\xff--></a>",
		"nul":                    "<a>\x00</a>",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			n, err := Parse([]byte(in))
			if err == nil || n != nil {
				t.Fatalf("Parse(%q) = %v, %v; want error", in, n, err)
			}
			var se *Error
			if !errors.As(err, &se) || se.Line < 1 {
				t.Errorf("error %#v is not an *Error with a line", err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error echoes content: %v", err)
			}
		})
	}
}

func TestLimits(t *testing.T) {
	nest := func(n int) []byte { return []byte(strings.Repeat("<a>", n) + strings.Repeat("</a>", n)) }
	if _, err := Parse(nest(MaxDepth)); err != nil {
		t.Errorf("max depth: %v", err)
	}
	if _, err := Parse(nest(MaxDepth + 1)); err == nil {
		t.Error("over depth accepted")
	}
	pad := func(n int) []byte { return []byte("<a>" + strings.Repeat("x", n-7) + "</a>") }
	if _, err := Parse(pad(MaxBytes)); err != nil {
		t.Errorf("max bytes: %v", err)
	}
	if _, err := Parse(pad(MaxBytes + 1)); err == nil {
		t.Error("over size accepted")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"<a/>", "<a xmlns:p=\"u\"><p:b x=\"1\">t</p:b></a>", "<!DOCTYPE a><a/>",
		"<?xml version=\"1.0\"?><a><![CDATA[x]]></a>", "<a><b></a>",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		n, err := Parse(data)
		if (n == nil) == (err == nil) {
			t.Fatalf("node %v, err %v", n, err)
		}
		if n != nil {
			check(t, n, 1)
		}
	})
}

func check(t *testing.T, n *Node, depth int) {
	if depth > MaxDepth || n.Line < 1 || n.Name.Local == "" {
		t.Fatalf("bad node %q line %d depth %d", n.Name.Local, n.Line, depth)
	}
	for _, c := range n.Children {
		check(t, c, depth+1)
	}
}
