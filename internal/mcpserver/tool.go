package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// scope ends every tool description.
const scope = " Scope: ISO 20022 XSD validation only; FedNow rules are NOT checked."

// tool describes a read-only tool whose output has the shape of Out.
func tool[Out any](name, title, description string) *mcp.Tool {
	no := false
	return &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: description + scope,
		Annotations: &mcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    true,
			IdempotentHint:  true,
			DestructiveHint: &no,
			OpenWorldHint:   &no,
		},
		OutputSchema: outputSchema[Out](),
	}
}

// outputSchema infers the schema of Out without the ["null","array"] type unions
// that some clients reject; lists are never null here.
func outputSchema[Out any]() *jsonschema.Schema {
	s, err := jsonschema.For[Out](nil)
	if err != nil {
		panic(err) // the output types are fixed at compile time
	}
	for _, p := range s.Properties {
		if len(p.Types) == 2 && p.Types[0] == "null" {
			p.Type, p.Types = p.Types[1], nil
		}
	}
	return s
}
