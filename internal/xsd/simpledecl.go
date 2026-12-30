package xsd

const maxTypeChain = 64

// simpleByName compiles a named simple type once, following its chain of bases.
func (l *loader) simpleByName(from element, name string) (*simpleType, error) {
	if t, seen := l.simple[name]; seen {
		if t == nil {
			return nil, from.errorf("circular simple type %s", name)
		}
		return t, nil
	}
	if l.openTypes() >= maxTypeChain {
		return nil, from.errorf("simple type chain is too long")
	}
	l.simple[name] = nil
	t, err := l.restriction(l.simpleDecls[name])
	if err != nil {
		return nil, err
	}
	l.simple[name] = t
	return t, nil
}

// openTypes counts the simple types still being compiled.
func (l *loader) openTypes() int {
	open := 0
	for _, t := range l.simple {
		if t == nil {
			open++
		}
	}
	return open
}

func (l *loader) restriction(decl element) (*simpleType, error) {
	r, err := decl.only("restriction")
	if err != nil {
		return nil, err
	}
	a, err := r.attrs("base")
	if err != nil {
		return nil, err
	}
	base, err := l.simpleRef(r, a["base"])
	if err != nil {
		return nil, err
	}
	t := &simpleType{prim: base.prim, base: base, facets: noFacets()}
	kids, err := r.children()
	if err != nil {
		return nil, err
	}
	for _, c := range kids {
		if err := addFacet(t, c); err != nil {
			return nil, err
		}
	}
	return t, nil
}
