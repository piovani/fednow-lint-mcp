package xsd

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// XSD regular expressions differ from Go's, so they are parsed here and
// re-emitted. Nothing from the source reaches Go's parser uninterpreted.

const (
	spaceSet    = `\x{20}\t\n\r`
	notSpaceSet = `\x{0}-\x{8}\x{B}\x{C}\x{E}-\x{1F}\x{21}-\x{10FFFF}`
	wordSet     = `\p{L}\p{M}\p{N}\p{S}`
	notWordSet  = `\p{P}\p{Z}\p{C}`
	maxGroups   = 64
)

var categories = strings.Fields("L Lu Ll Lt Lm Lo M Mn Mc Me N Nd Nl No P Pc Pd Ps Pe Pi Pf Po " +
	"Z Zs Zl Zp S Sm Sc Sk So C Cc Cf Co Cn")

type regexParser struct {
	src   []rune
	pos   int
	depth int
	out   strings.Builder
}

func compilePattern(src string) (*regexp.Regexp, error) {
	p := &regexParser{src: []rune(src)}
	err := p.expression()
	if err == nil && p.pos < len(p.src) {
		err = errors.New("unbalanced parenthesis")
	}
	if err != nil {
		return nil, fmt.Errorf("unsupported pattern %q: %w", src, err)
	}
	re, err := regexp.Compile(`\A(?:` + p.out.String() + `)\z`)
	if err != nil {
		return nil, fmt.Errorf("unsupported pattern %q: %w", src, err)
	}
	return re, nil
}

func (p *regexParser) peek() rune {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return -1
}

func (p *regexParser) next() rune {
	r := p.peek()
	if r >= 0 {
		p.pos++
	}
	return r
}

func (p *regexParser) literal(r rune) { fmt.Fprintf(&p.out, `\x{%X}`, r) }

// expression consumes branches until the end or an unmatched ")".
func (p *regexParser) expression() error {
	for {
		switch p.peek() {
		case -1, ')':
			return nil
		case '|':
			p.next()
			p.out.WriteByte('|')
			continue
		}
		if err := p.atom(); err != nil {
			return err
		}
		if err := p.quantifier(); err != nil {
			return err
		}
	}
}

func (p *regexParser) atom() error {
	switch r := p.next(); r {
	case '(':
		return p.group()
	case '.':
		p.out.WriteString(`[^\n\r]`)
	case '[':
		return p.class()
	case '\\':
		single, set, err := p.escape()
		if err != nil {
			return err
		}
		if set != "" {
			p.out.WriteString("[" + set + "]")
		} else {
			p.literal(single)
		}
	case '?', '*', '+', '{', '}', ']':
		return fmt.Errorf("unexpected %q", r)
	default:
		p.literal(r)
	}
	return nil
}

// group translates a parenthesised expression; the "(" is already consumed.
func (p *regexParser) group() error {
	if p.depth++; p.depth > maxGroups {
		return errors.New("groups nested too deeply")
	}
	p.out.WriteString("(?:")
	if err := p.expression(); err != nil {
		return err
	}
	if p.next() != ')' {
		return errors.New("unbalanced parenthesis")
	}
	p.depth--
	p.out.WriteByte(')')
	return nil
}

func (p *regexParser) number() (int, error) {
	start := p.pos
	for p.peek() >= '0' && p.peek() <= '9' {
		p.next()
	}
	return strconv.Atoi(string(p.src[start:p.pos]))
}

func (p *regexParser) quantifier() error {
	switch p.peek() {
	case '?', '*', '+':
		p.out.WriteRune(p.next())
	case '{':
		p.next()
		return p.repetition()
	}
	return nil
}

// repetition translates {n}, {n,} or {n,m}; the "{" is already consumed.
func (p *regexParser) repetition() error {
	bad := errors.New("malformed quantifier")
	low, err := p.number()
	if err != nil {
		return bad
	}
	q := "{" + strconv.Itoa(low)
	if p.peek() == ',' {
		p.next()
		q += ","
		if p.peek() != '}' {
			high, err := p.number()
			if err != nil {
				return bad
			}
			q += strconv.Itoa(high)
		}
	}
	if p.next() != '}' {
		return bad
	}
	p.out.WriteString(q + "}")
	return nil
}

// escape reads what follows a backslash: either one character, or the body of a
// character class.
func (p *regexParser) escape() (single rune, set string, err error) {
	r := p.next()
	switch r {
	case 'n':
		return '\n', "", nil
	case 'r':
		return '\r', "", nil
	case 't':
		return '\t', "", nil
	case '\\', '|', '.', '?', '*', '+', '(', ')', '{', '}', '-', '[', ']', '^':
		return r, "", nil
	case 's':
		return 0, spaceSet, nil
	case 'S':
		return 0, notSpaceSet, nil
	case 'd':
		return 0, `\p{Nd}`, nil
	case 'D':
		return 0, `\P{Nd}`, nil
	case 'w':
		return 0, wordSet, nil
	case 'W':
		return 0, notWordSet, nil
	case 'p', 'P':
		if p.next() != '{' {
			return 0, "", errors.New("malformed category escape")
		}
		start := p.pos
		for p.peek() != '}' {
			if p.next() < 0 {
				return 0, "", errors.New("malformed category escape")
			}
		}
		name := string(p.src[start:p.pos])
		p.next()
		if !slices.Contains(categories, name) {
			return 0, "", fmt.Errorf("unsupported category or block %s", name)
		}
		return 0, `\` + string(r) + "{" + name + "}", nil
	case -1:
		return 0, "", errors.New("trailing backslash")
	}
	return 0, "", fmt.Errorf(`unsupported escape \%c`, r)
}

// class translates a character class; the "[" is already consumed.
func (p *regexParser) class() error {
	p.out.WriteByte('[')
	if p.peek() == '^' {
		p.next()
		p.out.WriteByte('^')
	}
	for first := true; ; first = false {
		var err error
		switch r := p.next(); r {
		case -1:
			return errors.New("unterminated character class")
		case ']':
			if first {
				return errors.New("empty character class")
			}
			p.out.WriteByte(']')
			return nil
		case '[':
			return errors.New("unescaped [ in character class")
		case '-':
			err = p.classHyphen(first)
		default:
			err = p.classMember(r)
		}
		if err != nil {
			return err
		}
	}
}

// classHyphen accepts a literal "-", which may only open or close a class.
func (p *regexParser) classHyphen(first bool) error {
	if p.peek() == '[' {
		return errors.New("character class subtraction is not supported")
	}
	if !first && p.peek() != ']' {
		return errors.New("misplaced - in character class")
	}
	p.literal('-')
	return nil
}

// classMember translates one character, escape or range of a class.
func (p *regexParser) classMember(r rune) error {
	if r == '\\' {
		single, set, err := p.escape()
		if err != nil {
			return err
		}
		if set != "" {
			p.out.WriteString(set)
			return nil
		}
		r = single
	}
	p.literal(r)
	if !p.startsRange() {
		return nil
	}
	p.next()
	return p.rangeEnd(r)
}

// startsRange reports whether a "-" follows that joins two characters.
func (p *regexParser) startsRange() bool {
	if p.peek() != '-' || p.pos+1 >= len(p.src) {
		return false
	}
	after := p.src[p.pos+1]
	return after != ']' && after != '['
}

func (p *regexParser) rangeEnd(low rune) error {
	end := p.next()
	if end == '\\' {
		single, set, err := p.escape()
		if err != nil {
			return err
		}
		if set != "" {
			return errors.New("class escape used as a range end")
		}
		end = single
	}
	if end < low {
		return errors.New("reversed character range")
	}
	p.out.WriteByte('-')
	p.literal(end)
	return nil
}
