package report

import (
	"strings"
	"testing"

	"github.com/piovani/fednow-lint-mcp/internal/domain"
)

func contains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestResultShowsEverything(t *testing.T) {
	r := domain.Result{
		MessageTypes:     []string{"a", "b"},
		SchemasUsed:      []domain.SchemaUse{{MessageType: "a", Source: "user"}},
		SchemaWarnings:   []string{"x.xsd was NOT applied: bad"},
		Issues:           []domain.Issue{{Code: "C", Line: 3, Path: "/p", Message: "m"}, {Code: "D", Message: "n"}},
		Truncated:        true,
		SchemasUpdatedAt: "2026-01-01T00:00:00Z",
	}
	contains(t, Result(r),
		"ISO 20022 schema check: INVALID\n",
		"WARNING: x.xsd was NOT applied: bad\n",
		"Checked a with the user schema.\n",
		"Message types: a, b\n",
		"Envelope was NOT checked",
		"- C line 3 /p: m\n",
		"- D: n\n",
		"More issues exist",
		"Schemas last updated: 2026-01-01T00:00:00Z\n",
		domain.Notice)
}

func TestResultForValidMessage(t *testing.T) {
	text := Result(domain.Result{ISO20022Valid: true, EnvelopeChecked: true, MessageTypes: []string{"a"}})
	contains(t, text, "ISO 20022 schema check: VALID\n")
	for _, unwanted := range []string{"Envelope", "More issues", "WARNING", "last updated"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("unexpected %q in:\n%s", unwanted, text)
		}
	}
}

func TestSchemaList(t *testing.T) {
	contains(t, SchemaList(nil), NoSchemasHint, domain.Notice)
	contains(t, SchemaList([]domain.SchemaInfo{
		{MessageType: "a", Source: "user", File: "a.xsd", UpdatedAt: "d"},
		{File: "b.xsd", Error: "bad"},
	}), "2 schema file(s):", "- a (user, a.xsd, updated d)\n", "- b.xsd was REJECTED: bad\n", domain.Notice)
}
