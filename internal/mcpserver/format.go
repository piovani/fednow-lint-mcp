package mcpserver

import (
	"fmt"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

// Normalize makes empty lists serialize as [] and guarantees the notice.
func Normalize(r validator.Result) validator.Result {
	if r.MessageTypes == nil {
		r.MessageTypes = []string{}
	}
	if r.Issues == nil {
		r.Issues = []validator.Issue{}
	}
	if r.SchemasUsed == nil {
		r.SchemasUsed = []validator.SchemaUse{}
	}
	if r.SchemaWarnings == nil {
		r.SchemaWarnings = []string{}
	}
	r.Notice = validator.Notice
	return r
}

// Text renders a result for people and for clients that ignore structured content.
func Text(r validator.Result) string {
	var b strings.Builder
	status := "INVALID"
	if r.ISO20022Valid {
		status = "VALID"
	}
	fmt.Fprintf(&b, "ISO 20022 schema check: %s\n", status)
	for _, w := range r.SchemaWarnings {
		b.WriteString("WARNING: " + w + "\n")
	}
	for _, u := range r.SchemasUsed {
		fmt.Fprintf(&b, "Checked %s with the %s schema.\n", u.MessageType, u.Source)
	}
	if len(r.MessageTypes) > 0 {
		fmt.Fprintf(&b, "Message types: %s\n", strings.Join(r.MessageTypes, ", "))
		if !r.EnvelopeChecked {
			b.WriteString("Envelope was NOT checked: only AppHdr/Document elements are validated.\n")
		}
	}
	for _, i := range r.Issues {
		b.WriteString("- " + i.Code)
		if i.Line > 0 {
			fmt.Fprintf(&b, " line %d", i.Line)
		}
		if i.Path != "" {
			b.WriteString(" " + i.Path)
		}
		b.WriteString(": " + i.Message + "\n")
	}
	if r.Truncated {
		b.WriteString("More issues exist than are listed here.\n")
	}
	if r.SchemasUpdatedAt != "" {
		b.WriteString("Schemas last updated: " + r.SchemasUpdatedAt + "\n")
	}
	b.WriteString(validator.Notice)
	return b.String()
}
