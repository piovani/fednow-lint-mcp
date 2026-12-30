// Package report turns results and schema lists into text, for people and for
// clients that ignore structured content.
package report

import (
	"fmt"
	"strings"

	"github.com/piovani/fednow-lint-mcp/internal/domain"
)

// NoSchemasHint tells the user how to configure schemas.
const NoSchemasHint = "No schemas loaded. Download the ISO 20022 XSD files into a directory and start " +
	"the server with --schemas DIR or the FEDNOW_LINT_SCHEMAS environment variable."

// Result renders the outcome of one validation.
func Result(r domain.Result) string {
	var b strings.Builder
	writeSummary(&b, r)
	writeIssues(&b, r)
	if r.SchemasUpdatedAt != "" {
		b.WriteString("Schemas last updated: " + r.SchemasUpdatedAt + "\n")
	}
	b.WriteString(domain.Notice)
	return b.String()
}

// SchemaList renders the loaded and rejected schemas.
func SchemaList(schemas []domain.SchemaInfo) string {
	var b strings.Builder
	if len(schemas) == 0 {
		b.WriteString(NoSchemasHint + "\n")
	} else {
		fmt.Fprintf(&b, "%d schema file(s):\n", len(schemas))
		for _, s := range schemas {
			b.WriteString(schemaLine(s))
		}
	}
	b.WriteString(domain.Notice)
	return b.String()
}

func schemaLine(s domain.SchemaInfo) string {
	if s.Error != "" {
		return fmt.Sprintf("- %s was REJECTED: %s\n", domain.Printable(s.File), domain.Printable(s.Error))
	}
	return fmt.Sprintf("- %s (%s, %s, updated %s)\n", s.MessageType, s.Source, domain.Printable(s.File), s.UpdatedAt)
}

// writeSummary writes the verdict and what was checked.
func writeSummary(b *strings.Builder, r domain.Result) {
	status := "INVALID"
	if r.ISO20022Valid {
		status = "VALID"
	}
	fmt.Fprintf(b, "ISO 20022 schema check: %s\n", status)
	for _, w := range r.SchemaWarnings {
		b.WriteString("WARNING: " + w + "\n")
	}
	for _, u := range r.SchemasUsed {
		fmt.Fprintf(b, "Checked %s with the %s schema.\n", u.MessageType, u.Source)
	}
	if len(r.MessageTypes) == 0 {
		return
	}
	fmt.Fprintf(b, "Message types: %s\n", strings.Join(r.MessageTypes, ", "))
	if !r.EnvelopeChecked {
		b.WriteString("Envelope was NOT checked: only AppHdr/Document elements are validated.\n")
	}
}

func writeIssues(b *strings.Builder, r domain.Result) {
	for _, issue := range r.Issues {
		b.WriteString(issueLine(issue))
	}
	if r.Truncated {
		b.WriteString("More issues exist than are listed here.\n")
	}
}

func issueLine(i domain.Issue) string {
	line := "- " + i.Code
	if i.Line > 0 {
		line += fmt.Sprintf(" line %d", i.Line)
	}
	if i.Path != "" {
		line += " " + i.Path
	}
	return line + ": " + i.Message + "\n"
}
