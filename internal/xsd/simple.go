package xsd

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type primitive string

const (
	primString       primitive = "string"
	primBoolean      primitive = "boolean"
	primDecimal      primitive = "decimal"
	primDate         primitive = "date"
	primDateTime     primitive = "dateTime"
	primTime         primitive = "time"
	primGYear        primitive = "gYear"
	primGYearMonth   primitive = "gYearMonth"
	primGMonth       primitive = "gMonth"
	primBase64Binary primitive = "base64Binary"
)

var builtins = func() map[string]*simpleType {
	m := map[string]*simpleType{}
	for _, p := range []primitive{
		primString, primBoolean, primDecimal, primDate, primDateTime,
		primTime, primGYear, primGYearMonth, primGMonth, primBase64Binary,
	} {
		m[string(p)] = &simpleType{prim: p, facets: noFacets()}
	}
	return m
}()

// simpleType is one restriction step. Every step of the base chain applies.
type simpleType struct {
	prim primitive
	base *simpleType
	facets
}

type facets struct {
	enum                           []string // normalised values
	patterns                       []*regexp.Regexp
	patternSrc                     []string
	length, minLength, maxLength   int // -1 when unset
	totalDigits, fractionDigits    int // -1 when unset
	minInc, maxInc, minExc, maxExc *decimal
}

func noFacets() facets {
	return facets{length: -1, minLength: -1, maxLength: -1, totalDigits: -1, fractionDigits: -1}
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }

// collapse applies XSD whiteSpace="collapse", which knows only XML whitespace.
func collapse(s string) string { return strings.Join(strings.FieldsFunc(s, isSpace), " ") }

func (t *simpleType) normalize(raw string) string {
	if t.prim == primString {
		return raw
	}
	return collapse(raw)
}

// check returns "" when raw is valid. The message never includes raw.
func (t *simpleType) check(raw string) string {
	v := t.normalize(raw)
	var dec decimal
	var size int
	switch t.prim {
	case primString:
		size = utf8.RuneCountInString(v)
	case primBoolean:
		if v != "true" && v != "false" && v != "1" && v != "0" {
			return "value is not a valid boolean"
		}
	case primDecimal:
		var ok bool
		if dec, ok = parseDecimal(v); !ok {
			return "value is not a valid decimal"
		}
	case primBase64Binary:
		var ok bool
		if size, ok = base64Octets(v); !ok {
			return "value is not valid base64Binary"
		}
	default:
		if !validTemporal(t.prim, v) {
			return "value is not a valid " + string(t.prim)
		}
	}
	for s := t; s != nil; s = s.base {
		if msg := s.checkStep(v, dec, size); msg != "" {
			return msg
		}
	}
	return ""
}

func (t *simpleType) checkStep(v string, dec decimal, size int) string {
	if len(t.patterns) > 0 && !slices.ContainsFunc(t.patterns, func(re *regexp.Regexp) bool { return re.MatchString(v) }) {
		return "value does not match the required pattern " + list(t.patternSrc, " or ")
	}
	if len(t.enum) > 0 {
		key := v
		if t.prim == primDecimal {
			key = dec.String()
		}
		if !slices.Contains(t.enum, key) {
			return "value is not one of the allowed values: " + list(t.enum, ", ")
		}
	}
	switch {
	case t.length >= 0 && size != t.length:
		return "value must have length " + strconv.Itoa(t.length)
	case t.minLength >= 0 && size < t.minLength:
		return "value is shorter than minLength " + strconv.Itoa(t.minLength)
	case t.maxLength >= 0 && size > t.maxLength:
		return "value is longer than maxLength " + strconv.Itoa(t.maxLength)
	case t.totalDigits >= 0 && len(dec.whole)+len(dec.frac) > t.totalDigits:
		return "value has more digits than totalDigits " + strconv.Itoa(t.totalDigits)
	case t.fractionDigits >= 0 && len(dec.frac) > t.fractionDigits:
		return "value has more decimal places than fractionDigits " + strconv.Itoa(t.fractionDigits)
	case t.minInc != nil && dec.compare(*t.minInc) < 0:
		return "value must be at least " + t.minInc.String()
	case t.maxInc != nil && dec.compare(*t.maxInc) > 0:
		return "value must be at most " + t.maxInc.String()
	case t.minExc != nil && dec.compare(*t.minExc) <= 0:
		return "value must be greater than " + t.minExc.String()
	case t.maxExc != nil && dec.compare(*t.maxExc) >= 0:
		return "value must be less than " + t.maxExc.String()
	}
	return ""
}

// list joins schema-derived strings for a message, keeping it short.
func list(items []string, sep string) string {
	const maxItems, maxItem = 10, 80
	var out []string
	for i, s := range items {
		if i == maxItems {
			out = append(out, "... ("+strconv.Itoa(len(items)-i)+" more)")
			break
		}
		if len(s) > maxItem {
			s = strings.ToValidUTF8(s[:maxItem], "") + "..."
		}
		out = append(out, s)
	}
	return strings.Join(out, sep)
}

// decimal is an exact value: digits without leading (whole) or trailing (frac)
// zeros. Zero is never negative.
type decimal struct {
	neg         bool
	whole, frac string
}

func isDigits(s string) bool { return strings.Trim(s, "0123456789") == "" }

func parseDecimal(s string) (decimal, bool) {
	var d decimal
	if s != "" && (s[0] == '+' || s[0] == '-') {
		d.neg = s[0] == '-'
		s = s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole+frac == "" || !isDigits(whole) || !isDigits(frac) {
		return decimal{}, false
	}
	d.whole = strings.TrimLeft(whole, "0")
	d.frac = strings.TrimRight(frac, "0")
	if d.whole == "" && d.frac == "" {
		d.neg = false
	}
	return d, true
}

func (d decimal) compare(o decimal) int {
	if d.neg != o.neg {
		if d.neg {
			return -1
		}
		return 1
	}
	c := cmp.Or(cmp.Compare(len(d.whole), len(o.whole)), cmp.Compare(d.whole, o.whole), cmp.Compare(d.frac, o.frac))
	if d.neg {
		return -c
	}
	return c
}

func (d decimal) String() string {
	s := cmp.Or(d.whole, "0")
	if d.frac != "" {
		s += "." + d.frac
	}
	if d.neg {
		s = "-" + s
	}
	return s
}

// base64Octets checks the XSD lexical form and returns the decoded size.
func base64Octets(v string) (int, bool) {
	v = strings.ReplaceAll(v, " ", "")
	if len(v)%4 != 0 {
		return 0, false
	}
	body := strings.TrimRight(v, "=")
	pad := len(v) - len(body)
	if pad > 2 {
		return 0, false
	}
	for i := range len(body) {
		c := body[i]
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '+' && c != '/' {
			return 0, false
		}
	}
	// Unused bits before padding must be zero.
	if pad == 1 && !strings.ContainsRune("AEIMQUYcgkosw048", rune(body[len(body)-1])) ||
		pad == 2 && !strings.ContainsRune("AQgw", rune(body[len(body)-1])) {
		return 0, false
	}
	return len(v)/4*3 - pad, true
}

const (
	yearRe  = `-?([1-9][0-9]{4,}|[0-9]{4})`
	monthRe = `(0[1-9]|1[0-2])`
	dayRe   = `(0[1-9]|[12][0-9]|3[01])`
	clockRe = `(?:(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?|24:00:00(?:\.0+)?)`
	zoneRe  = `(?:Z|[+-](?:(?:0[0-9]|1[0-3]):[0-5][0-9]|14:00))?`
)

// Every form that has a year captures it first.
var temporal = map[primitive]*regexp.Regexp{
	primDate:       regexp.MustCompile(`\A` + yearRe + `-` + monthRe + `-` + dayRe + zoneRe + `\z`),
	primDateTime:   regexp.MustCompile(`\A` + yearRe + `-` + monthRe + `-` + dayRe + `T` + clockRe + zoneRe + `\z`),
	primTime:       regexp.MustCompile(`\A` + clockRe + zoneRe + `\z`),
	primGYear:      regexp.MustCompile(`\A` + yearRe + zoneRe + `\z`),
	primGYearMonth: regexp.MustCompile(`\A` + yearRe + `-` + monthRe + zoneRe + `\z`),
	primGMonth:     regexp.MustCompile(`\A--` + monthRe + zoneRe + `\z`),
}

func validTemporal(p primitive, v string) bool {
	m := temporal[p].FindStringSubmatch(v)
	if m == nil {
		return false
	}
	if p == primTime || p == primGMonth {
		return true
	}
	year := m[1]
	if strings.Trim(year, "0") == "" {
		return false // there is no year 0000
	}
	if p != primDate && p != primDateTime {
		return true
	}
	month, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	// The last four digits decide leap years, however long the year is.
	y, _ := strconv.Atoi(year[len(year)-4:])
	limit := [...]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}[month-1]
	if month == 2 && y%4 == 0 && (y%100 != 0 || y%400 == 0) {
		limit = 29
	}
	return day <= limit
}
