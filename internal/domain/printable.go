package domain

import (
	"strconv"
	"strings"
	"unicode"
)

// Printable quotes text that holds control characters, so that a file name cannot
// write lines or terminal sequences of its own into a report.
func Printable(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	return strconv.Quote(s)
}
