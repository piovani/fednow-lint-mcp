package xmltree

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// Checks for XML 1.0 rules that encoding/xml does not enforce.

var declaration = regexp.MustCompile(`^<\?xml` +
	`[ \t\r\n]+version[ \t\r\n]*=[ \t\r\n]*("1\.0"|'1\.0')` +
	`([ \t\r\n]+encoding[ \t\r\n]*=[ \t\r\n]*("[A-Za-z][A-Za-z0-9._-]*"|'[A-Za-z][A-Za-z0-9._-]*'))?` +
	`([ \t\r\n]+standalone[ \t\r\n]*=[ \t\r\n]*("(yes|no)"|'(yes|no)'))?` +
	`[ \t\r\n]*\?>$`)

var charReference = regexp.MustCompile(`&#(x[0-9A-Fa-f]+|[0-9]+);`)

// isChar reports whether r may appear in an XML 1.0 document.
func isChar(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' ||
		(r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF)
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// checkChars rejects forbidden characters anywhere, comments and instructions included.
func (p *parser) checkChars(data []byte) error {
	i := bytes.IndexFunc(data, func(r rune) bool { return !isChar(r) })
	if i < 0 {
		return nil
	}
	p.line = 1 + bytes.Count(data[:i], []byte("\n"))
	return p.fail("character not allowed in XML")
}

// checkReferences rejects numeric references to forbidden characters.
func (p *parser) checkReferences(raw []byte) error {
	for _, m := range charReference.FindAllSubmatch(raw, -1) {
		digits, base := string(m[1]), 10
		if digits[0] == 'x' {
			digits, base = digits[1:], 16
		}
		n, err := strconv.ParseUint(digits, base, 32)
		if err != nil || !isChar(rune(n)) {
			return p.fail("reference to a character not allowed in XML")
		}
	}
	return nil
}

// checkTag requires white space between the attributes of a start tag.
func (p *parser) checkTag(raw []byte) error {
	var quote byte
	for i, c := range raw {
		switch {
		case quote == 0:
			if c == '"' || c == '\'' {
				quote = c
			}
		case c == '<':
			return p.fail("malformed XML")
		case c == quote:
			quote = 0
			if i+1 < len(raw) && !isSpace(raw[i+1]) && raw[i+1] != '/' && raw[i+1] != '>' {
				return p.fail("missing space between attributes")
			}
		}
	}
	return p.checkReferences(raw)
}

// checkInstruction validates a processing instruction or the XML declaration.
func (p *parser) checkInstruction(target string, raw []byte, first bool) error {
	if strings.EqualFold(target, "xml") {
		switch {
		case !first || target != "xml":
			return p.fail("XML declaration is only allowed at the start")
		case !declaration.Match(raw):
			return p.fail("malformed XML declaration")
		}
		return nil
	}
	rest := raw[len("<?")+len(target):]
	if !isSpace(rest[0]) && string(rest) != "?>" {
		return p.fail("malformed processing instruction")
	}
	return nil
}
