// Package validator checks ISO 20022 XML messages against user-supplied XSD schemas.
package validator

import "context"

// Notice is attached to every result so no caller mistakes it for FedNow certification.
const Notice = "Checked against ISO 20022 XSD schemas only. FedNow-specific rules were NOT checked: " +
	"a message that passes here can still be rejected by the FedNow Service. " +
	"Not affiliated with or endorsed by the Federal Reserve."

// Issue codes. Issue messages never contain values taken from the message.
const (
	CodeMalformedXML  = "MALFORMED_XML"  // not well-formed, DOCTYPE, too deep
	CodeNoMessage     = "NO_MESSAGE"     // no ISO 20022 AppHdr or Document found
	CodeUnknownSchema = "UNKNOWN_SCHEMA" // no loaded schema for the namespace
)

// Issue is one problem found in a message.
type Issue struct {
	Code    string `json:"code" jsonschema:"stable machine-readable code"`
	Path    string `json:"path,omitempty" jsonschema:"slash-separated element path"`
	Line    int    `json:"line,omitempty" jsonschema:"1-based line in the input"`
	Message string `json:"message" jsonschema:"what is wrong"`
}

// Result is the outcome of validating one input.
type Result struct {
	ISO20022Valid      bool        `json:"iso20022_valid" jsonschema:"true when every message found matches its schema"`
	FedNowRulesChecked bool        `json:"fednow_rules_checked" jsonschema:"always false in this version"`
	MessageTypes       []string    `json:"message_types" jsonschema:"for example pacs.008.001.08"`
	EnvelopeChecked    bool        `json:"envelope_checked" jsonschema:"false when a wrapper around AppHdr/Document was skipped"`
	Issues             []Issue     `json:"issues"`
	Truncated          bool        `json:"truncated" jsonschema:"true when more issues exist than were returned"`
	SchemasUpdatedAt   string      `json:"schemas_updated_at,omitempty" jsonschema:"newest date of the schemas used, UTC"`
	SchemasUsed        []SchemaUse `json:"schemas_used" jsonschema:"which schema checked each message"`
	SchemaWarnings     []string    `json:"schema_warnings" jsonschema:"user schema files that failed to load and were NOT applied"`
	Notice             string      `json:"notice"`
}

// SchemaUse says which schema a message was checked against.
type SchemaUse struct {
	MessageType string `json:"message_type"`
	Source      string `json:"source" jsonschema:"bundled or user"`
}

// SchemaInfo describes one XSD file. Error is set when the file could not be loaded,
// in which case nothing is validated against it.
type SchemaInfo struct {
	MessageType string `json:"message_type"`
	Namespace   string `json:"namespace"`
	File        string `json:"file"`
	Source      string `json:"source" jsonschema:"bundled (shipped with the server) or user"`
	UpdatedAt   string `json:"updated_at,omitempty" jsonschema:"when the file was downloaded or last modified, UTC"`
	Error       string `json:"error,omitempty" jsonschema:"why the file was rejected"`
}

// Validator is what the MCP server and CLI depend on.
type Validator interface {
	Validate(ctx context.Context, xml []byte) (Result, error)
	Schemas() []SchemaInfo
}
