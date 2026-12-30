// Package mcpserver exposes a validator.Validator as MCP tools.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/piovani/fednow-lint-mcp/internal/validator"
)

// NoSchemasHint tells the user how to configure schemas.
const NoSchemasHint = "No schemas loaded. Download the ISO 20022 XSD files into a directory and start " +
	"the server with --schemas DIR or the FEDNOW_LINT_SCHEMAS environment variable."

// scope ends every tool description.
const scope = " Scope: ISO 20022 XSD validation only; FedNow rules are NOT checked."

type messageInput struct {
	XML string `json:"xml" jsonschema:"the XML message to validate"`
}

type fileInput struct {
	Path string `json:"path" jsonschema:"path of the XML file on the server machine, preferably absolute"`
}

type listInput struct{}

type schemaList struct {
	Schemas []validator.SchemaInfo `json:"schemas" jsonschema:"loaded XSD schemas"`
	Notice  string                 `json:"notice"`
}

// New returns an MCP server with read-only validation tools.
func New(v validator.Validator, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "fednow-lint-mcp", Version: version}, nil)

	mcp.AddTool(s, tool[validator.Result]("validate_message", "Validate XML message",
		"Validate an ISO 20022 XML message passed as text against the loaded XSD schemas. "+
			"To keep the message content out of the conversation, use validate_file instead."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in messageInput) (*mcp.CallToolResult, validator.Result, error) {
			return validate(ctx, v, []byte(in.XML))
		})

	mcp.AddTool(s, tool[validator.Result]("validate_file", "Validate XML file",
		"Validate an ISO 20022 XML file against the loaded XSD schemas. The server reads the file itself, "+
			"so its content is not sent to the model. Files up to 2 MiB."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in fileInput) (*mcp.CallToolResult, validator.Result, error) {
			data, err := ReadMessageFile(in.Path)
			if err != nil {
				return nil, validator.Result{}, err
			}
			res, out, err := validate(ctx, v, data)
			if err != nil {
				// The cause is withheld: it could quote the file.
				msg := "validation of the file could not be completed"
				if len(v.Schemas()) == 0 {
					msg += ". " + NoSchemasHint
				}
				return nil, out, errors.New(msg)
			}
			return res, out, nil
		})

	mcp.AddTool(s, tool[schemaList]("list_schemas", "List loaded schemas",
		"List the ISO 20022 XSD schemas this server has loaded."),
		func(context.Context, *mcp.CallToolRequest, listInput) (*mcp.CallToolResult, schemaList, error) {
			out := schemaList{Schemas: append([]validator.SchemaInfo{}, v.Schemas()...), Notice: validator.Notice}
			return text(listText(out.Schemas)), out, nil
		})

	return s
}

func validate(ctx context.Context, v validator.Validator, data []byte) (*mcp.CallToolResult, validator.Result, error) {
	r, err := v.Validate(ctx, data)
	if err != nil {
		return nil, validator.Result{}, err
	}
	r = Normalize(r)
	return text(Text(r)), r, nil
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func listText(schemas []validator.SchemaInfo) string {
	var b strings.Builder
	if len(schemas) == 0 {
		b.WriteString(NoSchemasHint + "\n")
	} else {
		fmt.Fprintf(&b, "%d schema file(s):\n", len(schemas))
		for _, s := range schemas {
			if s.Error != "" {
				fmt.Fprintf(&b, "- %s was REJECTED: %s\n", s.File, s.Error)
				continue
			}
			fmt.Fprintf(&b, "- %s (%s, %s, updated %s)\n", s.MessageType, s.Source, s.File, s.UpdatedAt)
		}
	}
	b.WriteString(validator.Notice)
	return b.String()
}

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
