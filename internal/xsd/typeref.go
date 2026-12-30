package xsd

import (
	"strings"
)

func (l *loader) elementDecl(e element, allowed ...string) (string, elemType, error) {
	a, err := e.attrs(allowed...)
	if err != nil {
		return "", elemType{}, err
	}
	if err := checkName(e, a["name"]); err != nil {
		return "", elemType{}, err
	}
	if err := e.empty(); err != nil {
		return "", elemType{}, err
	}
	if a["type"] == "" {
		return "", elemType{}, e.errorf("element %s has no type attribute", a["name"])
	}
	typ, err := l.typeRef(e, a["type"])
	return a["name"], typ, err
}

// qname resolves a QName to a built-in (builtin true) or a name in the target
// namespace.
func (l *loader) qname(e element, q string) (local string, builtin bool, err error) {
	q = collapse(q)
	prefix, local, found := strings.Cut(q, ":")
	if !found {
		prefix, local = "", q
	}
	ns, ok := e.scope[prefix]
	switch {
	case !ok && prefix != "":
		return "", false, e.errorf("undeclared prefix in %q", q)
	case ns == xsdNS:
		return local, true, nil
	case ns != l.s.namespace:
		return "", false, e.errorf("type %q is not in the target namespace", q)
	}
	return local, false, nil
}

func (l *loader) typeRef(e element, q string) (elemType, error) {
	name, builtin, err := l.qname(e, q)
	if err != nil {
		return elemType{}, err
	}
	if !builtin {
		if ct := l.complex[name]; ct != nil {
			return elemType{complex: ct}, nil
		}
	}
	st, err := l.simpleRef(e, q)
	return elemType{simple: st}, err
}

func (l *loader) simpleRef(e element, q string) (*simpleType, error) {
	name, builtin, err := l.qname(e, q)
	if err != nil {
		return nil, err
	}
	if builtin {
		if t := builtins[name]; t != nil {
			return t, nil
		}
		return nil, e.errorf("unsupported built-in type %s", name)
	}
	if _, ok := l.simpleDecls[name]; !ok {
		return nil, e.errorf("unknown simple type %s", name)
	}
	return l.simpleByName(e, name)
}
