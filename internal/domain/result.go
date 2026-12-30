// Package domain holds what the validator talks about: results, issues and schemas.
// It depends only on the standard library and does no input or output.
package domain

import (
	"slices"
	"strings"
)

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

// MaxIssues is how many issues a result lists before it is marked as truncated.
const MaxIssues = 100

// Issue is one problem found in a message.
type Issue struct {
	Code    string `json:"code" jsonschema:"stable machine-readable code"`
	Path    string `json:"path,omitempty" jsonschema:"slash-separated element path"`
	Line    int    `json:"line,omitempty" jsonschema:"1-based line in the input"`
	Message string `json:"message" jsonschema:"what is wrong"`
}

// SchemaUse says which schema a message was checked against.
type SchemaUse struct {
	MessageType string `json:"message_type"`
	Source      string `json:"source" jsonschema:"bundled or user"`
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
	SchemasUsed        []SchemaUse `json:"schemas_used" jsonschema:"the schemas the messages were checked against, each listed once"`
	SchemaWarnings     []string    `json:"schema_warnings" jsonschema:"user schema files that failed to load and were NOT applied"`
	Notice             string      `json:"notice"`
}

// NewResult returns an empty result. EnvelopeChecked starts true and is cleared
// by whatever finds that part of the input was not checked.
func NewResult() Result {
	return Result{EnvelopeChecked: true}.Normalized()
}

// Normalized returns a copy whose empty lists serialize as [] and that carries the notice.
func (r Result) Normalized() Result {
	r.MessageTypes = notNil(r.MessageTypes)
	r.Issues = notNil(r.Issues)
	r.SchemasUsed = notNil(r.SchemasUsed)
	r.SchemaWarnings = notNil(r.SchemaWarnings)
	r.Notice = Notice
	return r
}

// Full reports whether no more issues fit, and marks the result as truncated if so.
// Call it only when there is an issue to add.
func (r *Result) Full() bool {
	full := len(r.Issues) >= MaxIssues
	r.Truncated = r.Truncated || full
	return full
}

// AddIssue records an issue, or marks the result as truncated when it is full.
func (r *Result) AddIssue(issue Issue) {
	if r.Full() {
		return
	}
	issue.Path = shortenPath(issue.Path)
	r.Issues = append(r.Issues, issue)
}

// AddMessage records that a message was checked against the given schema. Each
// schema is listed once, however many messages it checked.
func (r *Result) AddMessage(schema SchemaInfo) {
	use := SchemaUse{MessageType: schema.MessageType, Source: schema.Source}
	if !slices.Contains(r.SchemasUsed, use) {
		r.MessageTypes = append(r.MessageTypes, schema.MessageType)
		r.SchemasUsed = append(r.SchemasUsed, use)
	}
	// RFC 3339 timestamps in UTC order as strings.
	r.SchemasUpdatedAt = slices.Max([]string{r.SchemasUpdatedAt, schema.UpdatedAt})
}

// WarnRejected records a schema file that was not applied.
func (r *Result) WarnRejected(schema SchemaInfo) {
	r.SchemaWarnings = append(r.SchemaWarnings, Printable(schema.File)+" was NOT applied: "+Printable(schema.Error))
}

// Shorten cuts a name taken from the input, so that a result stays small.
func Shorten(s string) string {
	const limit = 64
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "") + "..."
}

// shortenPath keeps the end of a long path, which is what locates the problem.
func shortenPath(path string) string {
	const limit = 512
	if len(path) <= limit {
		return path
	}
	return "..." + strings.ToValidUTF8(path[len(path)-limit:], "")
}

func notNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
