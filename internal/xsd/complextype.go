package xsd

import (
	"slices"
)

func (l *loader) complexInto(e element, ct *complexType) error {
	kids, err := e.children()
	if err != nil {
		return err
	}
	var root *particle
	if len(kids) > 0 {
		switch kind := kids[0].Name.Local; {
		case kind != "sequence" && kind != "choice" && kind != "simpleContent":
			return e.unsupported(kids[0])
		case len(kids) > 1:
			return e.unsupported(kids[1])
		case kind == "simpleContent":
			return l.simpleContent(kids[0], ct)
		}
		if root, err = l.particle(kids[0]); err != nil {
			return err
		}
	}
	if ct.model, err = compileModel(root, l.s.namespace); err != nil {
		return e.errorf("%w", err)
	}
	return nil
}

func (l *loader) simpleContent(e element, ct *complexType) error {
	if _, err := e.attrs(); err != nil {
		return err
	}
	ext, err := e.only("extension")
	if err != nil {
		return err
	}
	a, err := ext.attrs("base")
	if err != nil {
		return err
	}
	if ct.simple, err = l.simpleRef(ext, a["base"]); err != nil {
		return err
	}
	kids, err := ext.children()
	if err != nil {
		return err
	}
	for _, c := range kids {
		if c.Name.Local != "attribute" {
			return ext.unsupported(c)
		}
		if err := l.addAttribute(ct, c); err != nil {
			return err
		}
	}
	return nil
}

func (l *loader) addAttribute(ct *complexType, c element) error {
	a, err := c.attrs("name", "type", "use")
	if err != nil {
		return err
	}
	if err := c.empty(); err != nil {
		return err
	}
	if err := checkName(c, a["name"]); err != nil {
		return err
	}
	if use := a["use"]; use != "" && use != "optional" && use != "required" {
		return c.errorf("unsupported attribute use %q", use)
	}
	if slices.ContainsFunc(ct.attrs, func(x attribute) bool { return x.name == a["name"] }) {
		return c.errorf("duplicate attribute %s", a["name"])
	}
	typ, err := l.simpleRef(c, a["type"])
	if err != nil {
		return err
	}
	ct.attrs = append(ct.attrs, attribute{a["name"], typ, a["use"] == "required"})
	return nil
}
