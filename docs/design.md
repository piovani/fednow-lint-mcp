# Design

**Goal:** A local MCP server that lets a bank developer, using any MCP-capable AI, check FedNow integration
messages against ISO 20022 XSD schemas before sending them.

**Architecture:** clean architecture, with dependencies pointing inwards.

| Layer | Packages |
|---|---|
| Domain | `domain` |
| Use case | `app` |
| Libraries | `xmltree` (safe parsing), `xsd` (generic schema engine) |
| Adapters | `cli`, `mcpserver`, `report` (input and output); `schemasource`, `bundled`, `messagefile` (data) |
| Wiring | `validator`, `cmd/fednow-lint-mcp` |

The domain types carry `json` and `jsonschema` tags: they are the published output of the tools, and separate
transfer objects would only duplicate them. The official schemas are built in; an optional user directory adds
or replaces them.

**Tech Stack:** Go 1.26+, `github.com/modelcontextprotocol/go-sdk` v1.9.1, stdio transport, `xmllint` as test oracle.

## Global Constraints
- ISO 20022 schema validation only. No FedNow rules. Every result carries `validator.Notice`.
- The official ISO 20022 schemas are embedded unmodified, with download date and hash (`internal/bundled`), under the
  ISO 20022 IPR policy and the SWIFTStandards license. Nothing from MyStandards, Moov or the Federal Reserve.
- Works with any MCP client: stdio, plain JSON Schema inputs, text and structured output, no vendor features.
- No network calls. Message content is never logged; issue messages never echo values from the message.
- Money or numbers are never converted to `float64` for checks.
- Only `go-sdk` and its dependencies; standard library otherwise. No CGO.

## Behaviour that must hold
- DOCTYPE, entity tricks, huge or deeply nested input → `MALFORMED_XML`, no crash.
- Right element names in the wrong namespace → rejected.
- Envelope with several messages → each checked; one failure makes the result invalid.
- A user schema that fails to load is named in every result, so the bundled one is never used silently.
- XSD construct the engine does not support → load fails loudly, never silently passes.

## Interfaces
- `internal/domain`: `Result`, `Issue`, `SchemaInfo`, codes, `Notice`; `internal/app`: `Validator`.
  `internal/validator` re-exports them.
- `xmltree.Parse(data []byte) (*xmltree.Node, error)`;
  `type Node struct { Name xml.Name; Attr []xml.Attr; Children []*Node; Text string; Line int }`.
  `const MaxBytes = 2 << 20`, `const MaxDepth = 64`.
- `xsd.Load(r io.Reader) (*xsd.Schema, error)`; `(*Schema).Namespace() string`;
  `(*Schema).Validate(root *xmltree.Node) []xsd.Violation`; `type Violation struct { Code, Path string; Line int; Message string }`.
- `validator.Load(dir string) (*validator.Engine, error)` (user directory only), `validator.LoadWithBundled(dir)` (what the binary uses),
  both implement `Validator`.
- `mcpserver.New(v validator.Validator, version string) *mcp.Server`. Tools, all read-only:
  `validate_message {xml}`, `validate_file {path}` (content never reaches the model), `list_schemas {}`.
- Binary `fednow-lint-mcp [--schemas DIR] [--version]`; env `FEDNOW_LINT_SCHEMAS`.
  `fednow-lint-mcp validate FILE...` for CI use: exit 0 valid, 1 invalid, 2 usage or setup error.
