package xmltree

import "testing"

func TestRejectsMalformedXMLThatTheStandardDecoderAccepts(t *testing.T) {
	cases := map[string]string{
		"surrogate character reference":       `<a>&#xD800;</a>`,
		"surrogate reference in attribute":    `<a b="&#xDFFF;"/>`,
		"null character reference":            `<a>&#0;</a>`,
		"non-character reference":             `<a>&#xFFFE;</a>`,
		"control character in comment":        "<a><!-- \x01 --></a>",
		"control character in instruction":    "<a><?p \x0b?></a>",
		"non-character in comment":            "<a><!-- \uffff --></a>",
		"no space between attributes":         `<a b="1"c="2"/>`,
		"no space after namespace":            `<a xmlns="u"xmlns:z="v"></a>`,
		"less-than in attribute value":        `<a b="<"/>`,
		"no space after instruction target":   `<a><?p$x?></a>`,
		"declaration without version":         `<?xml encoding="UTF-8"?><a/>`,
		"declaration with garbage":            `<?xml garbage?><a/>`,
		"declaration in the wrong order":      `<?xml version="1.0" standalone="yes" encoding="UTF-8"?><a/>`,
		"declaration with bad standalone":     `<?xml version="1.0" standalone="maybe"?><a/>`,
		"declaration without attribute space": `<?xml version="1.0"encoding="UTF-8"?><a/>`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err == nil {
				t.Errorf("Parse(%q) accepted malformed XML", doc)
			}
		})
	}
}

func TestAcceptsWellFormedXMLNearTheRejectedForms(t *testing.T) {
	cases := map[string]string{
		"full declaration":           `<?xml version='1.0' encoding="utf-8" standalone='no' ?><a/>`,
		"legal character references": `<a b="&#x9;&#65;">&#x10FFFF;&#xD7FF;&#xE000;&#xFFFD;</a>`,
		"reference text in CDATA":    `<a><![CDATA[&#xD800; b="1"c="2"]]></a>`,
		"reference text in comment":  `<a><!-- &#xD800; --></a>`,
		"instruction":                `<a><?p?><?q x="1"y="2"?></a>`,
		"quotes and greater-than":    `<a b='"x">' c = "'" ></a >`,
		"tab and line breaks":        "<a\tb=\"1\"\r\n c=\"2\"/>",
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(doc)); err != nil {
				t.Errorf("Parse(%q) = %v", doc, err)
			}
		})
	}
}

func TestMalformedCharacterReportsItsLine(t *testing.T) {
	_, err := Parse([]byte("<a>\n\n<!-- \x01 -->\n</a>"))
	if e, ok := err.(*Error); !ok || e.Line != 3 {
		t.Errorf("err = %v, want line 3", err)
	}
}
