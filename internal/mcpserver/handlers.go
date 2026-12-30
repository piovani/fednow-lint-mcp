package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/piovani/fednow-lint-mcp/internal/app"
	"github.com/piovani/fednow-lint-mcp/internal/domain"
	"github.com/piovani/fednow-lint-mcp/internal/messagefile"
	"github.com/piovani/fednow-lint-mcp/internal/report"
)

type messageInput struct {
	XML string `json:"xml" jsonschema:"the XML message to validate"`
}

type fileInput struct {
	Path string `json:"path" jsonschema:"path of the XML file on the server machine, preferably absolute"`
}

type listInput struct{}

type schemaList struct {
	Schemas []domain.SchemaInfo `json:"schemas" jsonschema:"loaded XSD schemas"`
	Notice  string              `json:"notice"`
}

type handlers struct {
	validator app.Validator
}

func (h handlers) validateMessage(ctx context.Context, _ *mcp.CallToolRequest, in messageInput) (*mcp.CallToolResult, domain.Result, error) {
	return h.validate(ctx, []byte(in.XML))
}

func (h handlers) validateFile(ctx context.Context, _ *mcp.CallToolRequest, in fileInput) (*mcp.CallToolResult, domain.Result, error) {
	data, err := messagefile.Read(in.Path)
	if err != nil {
		return nil, domain.Result{}, err
	}
	res, out, err := h.validate(ctx, data)
	if err != nil {
		return nil, domain.Result{}, h.hiddenFailure()
	}
	return res, out, nil
}

func (h handlers) listSchemas(context.Context, *mcp.CallToolRequest, listInput) (*mcp.CallToolResult, schemaList, error) {
	out := schemaList{Schemas: append([]domain.SchemaInfo{}, h.validator.Schemas()...), Notice: domain.Notice}
	return textResult(report.SchemaList(out.Schemas)), out, nil
}

func (h handlers) validate(ctx context.Context, data []byte) (*mcp.CallToolResult, domain.Result, error) {
	r, err := h.validator.Validate(ctx, data)
	if err != nil {
		return nil, domain.Result{}, err
	}
	r = r.Normalized()
	return textResult(report.Result(r)), r, nil
}

// hiddenFailure reports that a file could not be validated. The cause is withheld
// because it could quote the file.
func (h handlers) hiddenFailure() error {
	msg := "validation of the file could not be completed"
	if len(h.validator.Schemas()) == 0 {
		msg += ". " + report.NoSchemasHint
	}
	return errors.New(msg)
}

func textResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}
