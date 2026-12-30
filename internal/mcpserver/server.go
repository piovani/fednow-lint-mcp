// Package mcpserver exposes a validator as MCP tools.
package mcpserver

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/messagefile"
)

// MaxFileBytes is the largest message file that validate_file reads.
const MaxFileBytes = messagefile.MaxBytes

// New returns an MCP server with read-only validation tools.
func New(v app.Validator, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "fednow-lint-mcp", Version: version}, nil)
	h := handlers{validator: v}

	mcp.AddTool(s, tool[domain.Result]("validate_message", "Validate XML message",
		"Validate an ISO 20022 XML message passed as text against the loaded XSD schemas. "+
			"To keep the message content out of the conversation, use validate_file instead."), h.validateMessage)

	mcp.AddTool(s, tool[domain.Result]("validate_file", "Validate XML file",
		"Validate an ISO 20022 XML file against the loaded XSD schemas. The server reads the file itself, "+
			"so its content is not sent to the model. Files up to 2 MiB."), h.validateFile)

	mcp.AddTool(s, tool[schemaList]("list_schemas", "List loaded schemas",
		"List the ISO 20022 XSD schemas this server has loaded."), h.listSchemas)

	return s
}
