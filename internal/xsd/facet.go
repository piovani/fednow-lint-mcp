package xsd

import (
	"strconv"
)

// facetSlot says where the value of a facet is stored. Pattern and enumeration
// use neither field.
type facetSlot struct {
	applies bool
	length  *int
	bound   **decimal
}

func slotFor(t *simpleType, facet string) (facetSlot, bool) {
	isLength := t.prim == primString || t.prim == primBase64Binary
	isNumber := t.prim == primDecimal
	switch facet {
	case "pattern":
		return facetSlot{applies: true}, true
	case "enumeration":
		return facetSlot{applies: t.prim == primString || isNumber}, true
	case "length":
		return facetSlot{applies: isLength, length: &t.length}, true
	case "minLength":
		return facetSlot{applies: isLength, length: &t.minLength}, true
	case "maxLength":
		return facetSlot{applies: isLength, length: &t.maxLength}, true
	case "totalDigits":
		return facetSlot{applies: isNumber, length: &t.totalDigits}, true
	case "fractionDigits":
		return facetSlot{applies: isNumber, length: &t.fractionDigits}, true
	case "minInclusive":
		return facetSlot{applies: isNumber, bound: &t.minInc}, true
	case "maxInclusive":
		return facetSlot{applies: isNumber, bound: &t.maxInc}, true
	case "minExclusive":
		return facetSlot{applies: isNumber, bound: &t.minExc}, true
	case "maxExclusive":
		return facetSlot{applies: isNumber, bound: &t.maxExc}, true
	}
	return facetSlot{}, false
}

// addFacet applies one restriction, such as maxLength, to a simple type.
func addFacet(t *simpleType, c element) error {
	facet := c.Name.Local
	slot, known := slotFor(t, facet)
	if !known {
		return c.errorf("unsupported facet %s", facet)
	}
	if !slot.applies {
		return c.errorf("facet %s is not supported on %s", facet, t.prim)
	}
	v, err := facetValue(c)
	if err != nil {
		return err
	}
	switch {
	case facet == "pattern":
		return addPattern(t, c, v)
	case facet == "enumeration":
		return addEnumeration(t, c, v)
	case slot.bound != nil:
		return setBound(slot.bound, c, v)
	}
	return setLength(slot.length, c, v)
}

func facetValue(c element) (string, error) {
	a, err := c.attrs("value")
	if err != nil {
		return "", err
	}
	if err := c.empty(); err != nil {
		return "", err
	}
	v, ok := a["value"]
	if !ok {
		return "", c.errorf("facet %s has no value", c.Name.Local)
	}
	return v, nil
}

func addPattern(t *simpleType, c element, v string) error {
	re, err := compilePattern(v)
	if err != nil {
		return c.errorf("%w", err)
	}
	t.patterns = append(t.patterns, re)
	t.patternSrc = append(t.patternSrc, v)
	return nil
}

func addEnumeration(t *simpleType, c element, v string) error {
	if t.base.check(v) != "" {
		return c.errorf("enumeration value %q is not valid for the base type", v)
	}
	if t.prim == primDecimal {
		d, _ := parseDecimal(collapse(v))
		v = d.String()
	}
	t.enum = append(t.enum, v)
	return nil
}

func setBound(bound **decimal, c element, v string) error {
	d, ok := parseDecimal(collapse(v))
	if !ok || *bound != nil {
		return c.errorf("invalid or repeated %s", c.Name.Local)
	}
	*bound = &d
	return nil
}

func setLength(length *int, c element, v string) error {
	n, err := strconv.Atoi(collapse(v))
	if err != nil || n < 0 || *length >= 0 || c.Name.Local == "totalDigits" && n == 0 {
		return c.errorf("invalid or repeated %s", c.Name.Local)
	}
	*length = n
	return nil
}
