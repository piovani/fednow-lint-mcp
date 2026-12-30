# AGENTS.md

Local MCP server that checks ISO 20022 XML messages against bundled or user-supplied XSD schemas. Go, stdio transport.

## Map

| Path | Contents |
|---|---|
| `cmd/fednow-lint-mcp` | Binary: flags, `validate` command, stdio server start |
| `internal/mcpserver` | MCP tools `validate_message`, `validate_file`, `list_schemas`; text rendering |
| `internal/validator` | Facade: schema loading, message discovery, `Result` and `Issue` types |
| `internal/xsd` | Schema engine |
| `internal/bundled` | Embedded official schemas, `manifest.json` (dates, hashes), `NOTICE` |
| `internal/xmltree` | Safe XML parsing with size and depth limits |
| `testdata/schemas`, `testdata/cases` | Synthetic schemas and messages written for this repository |
| `scripts/smoke.sh` | stdio smoke test for a binary or a Docker image |
| `docs/publishing.md` | Release and directory submission steps |

Data flow: `xmltree` -> `xsd` -> `validator` -> `mcpserver` and `cmd`.

## Commands

```sh
go build ./...
go vet ./...
go test -race ./...              # install xmllint (libxml2-utils) to run the comparison tests
golangci-lint run
go build -o fednow-lint-mcp ./cmd/fednow-lint-mcp && scripts/smoke.sh ./fednow-lint-mcp
docker build -t fednow-lint-mcp . && scripts/smoke.sh docker run --rm -i fednow-lint-mcp
```

## Rules

- ISO 20022 schema validation only. No FedNow rules. Every result carries `validator.Notice`.
- The only official files are the unmodified ISO 20022 schemas in `internal/bundled/xsd`. Never edit them; when
  one changes, update its hash and date in `manifest.json`. Never commit anything from Swift MyStandards, Moov or
  the Federal Reserve, or real payment data. Test messages are synthetic.
- No network calls. Never log message content; issue messages never echo values from the message.
- Never convert money or numbers to `float64` for checks.
- Dependencies: the MCP go-sdk and what it brings; otherwise the standard library. No CGO.
- Unsupported XSD constructs must make loading fail, never pass silently.
- Stdout belongs to the MCP protocol while serving; diagnostics go to stderr.
- Commits: English, one imperative line, on a feature branch, never on `main`.
