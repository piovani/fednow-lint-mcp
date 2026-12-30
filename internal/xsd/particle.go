package xsd

import (
	"slices"
	"strconv"
	"strings"
)

// particle reads an element, any, sequence or choice. Nesting is bounded by
// xmltree.MaxDepth.
func (l *loader) particle(e element) (*particle, error) {
	var p *particle
	var a map[string]string
	var err error
	switch e.Name.Local {
	case "element":
		p, a, err = l.elementParticle(e)
	case "any":
		p, a, err = l.wildcardParticle(e)
	case "sequence":
		p, a, err = l.groupParticle(e, kindSequence)
	case "choice":
		p, a, err = l.groupParticle(e, kindChoice)
	default:
		return nil, e.errorf("unsupported construct %s", e.Name.Local)
	}
	if err != nil {
		return nil, err
	}
	if p.min, p.max, err = occurs(e, a); err != nil {
		return nil, err
	}
	return p, nil
}

func (l *loader) elementParticle(e element) (*particle, map[string]string, error) {
	allowed := []string{"name", "type", "minOccurs", "maxOccurs"}
	name, typ, err := l.elementDecl(e, allowed...)
	if err != nil {
		return nil, nil, err
	}
	a, err := e.attrs(allowed...)
	return &particle{kind: kindElement, leaf: &leaf{name: name, typ: typ}}, a, err
}

func (l *loader) wildcardParticle(e element) (*particle, map[string]string, error) {
	a, err := e.attrs("namespace", "processContents", "minOccurs", "maxOccurs")
	if err != nil {
		return nil, nil, err
	}
	leaf, err := wildcard(e, a, l.s.namespace)
	return &particle{kind: kindWildcard, leaf: leaf}, a, err
}

func (l *loader) groupParticle(e element, kind particleKind) (*particle, map[string]string, error) {
	a, err := e.attrs("minOccurs", "maxOccurs")
	if err != nil {
		return nil, nil, err
	}
	kids, err := e.children()
	if err != nil {
		return nil, nil, err
	}
	p := &particle{kind: kind}
	for _, c := range kids {
		child, err := l.particle(c)
		if err != nil {
			return nil, nil, err
		}
		p.children = append(p.children, child)
	}
	return p, a, nil
}

func occurs(e element, a map[string]string) (low, high int, err error) {
	low, high = 1, 1
	if v, ok := a["minOccurs"]; ok {
		if low, err = strconv.Atoi(collapse(v)); err != nil || low < 0 {
			return 0, 0, e.errorf("invalid minOccurs")
		}
	}
	if v, ok := a["maxOccurs"]; ok {
		if collapse(v) == "unbounded" {
			return low, unbounded, nil
		}
		if high, err = strconv.Atoi(collapse(v)); err != nil || high < 0 {
			return 0, 0, e.errorf("invalid maxOccurs")
		}
	}
	if low > high {
		return 0, 0, e.errorf("minOccurs is greater than maxOccurs")
	}
	return low, high, nil
}

func wildcard(e element, a map[string]string, target string) (*leaf, error) {
	if err := e.empty(); err != nil {
		return nil, err
	}
	l := &leaf{wildcard: true}
	ns, present := a["namespace"]
	switch collapse(ns) {
	case "##any":
	case "##other":
		l.otherNS = true
	default:
		if !present {
			break // the default is ##any
		}
		uris, err := wildcardURIs(e, ns, target)
		if err != nil {
			return nil, err
		}
		l.uris = uris
	}
	switch a["processContents"] {
	case "lax":
	case "skip":
		l.skip = true
	default:
		return nil, e.errorf("processContents must be lax or skip (strict is not supported)")
	}
	return l, nil
}

// wildcardURIs reads an explicit list of namespaces, sorted and without repeats.
func wildcardURIs(e element, list, target string) ([]string, error) {
	var uris []string
	for _, uri := range strings.FieldsFunc(list, isSpace) {
		switch {
		case uri == "##targetNamespace":
			uri = target
		case uri == "##local":
			uri = ""
		case strings.HasPrefix(uri, "##"):
			return nil, e.errorf("unsupported wildcard namespace %q", list)
		}
		uris = append(uris, uri)
	}
	if uris == nil {
		return nil, e.errorf("empty wildcard namespace")
	}
	slices.Sort(uris)
	return slices.Compact(uris), nil
}
