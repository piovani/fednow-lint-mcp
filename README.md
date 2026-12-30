# fednow-lint-mcp

fednow-lint-mcp is an MCP (Model Context Protocol) server that validates FedNow integration messages in
ISO 20022 XML (pacs.008, pacs.002, pacs.004, head.001) against XSD schemas that you provide. Validation runs
locally, over stdio. It works with any MCP client that can start a local server, and it also has a command line
mode for scripts and CI.

## Limitations

Read this before relying on a result.

- **ISO 20022 XSD schema validation only.**
- **No FedNow rules are checked.** A message that passes here can still be rejected by the FedNow Service.
  Every result carries `"fednow_rules_checked": false`.
- **It is not certification** and does not replace testing with the FedNow Service.
- **No affiliation.** This project is not affiliated with or endorsed by the Federal Reserve, Swift or ISO.
- **No schemas are included.** You download them yourself (see below).
- Only `AppHdr` and `Document` elements are validated. A wrapper around them is skipped, and the result says so
  (`"envelope_checked": false`).
- The XSD engine covers the constructs it was written for. A schema that uses anything else fails to load with an
  error; it is not silently ignored.
- Input is limited to 2 MiB and 64 levels of nesting. Documents with a DOCTYPE are rejected.

## 1. Get the XSD schemas

The XSD files are not shipped with this project because their redistribution is restricted. Obtain them yourself,
under the terms of the source:

- the [iso20022.org message catalogue](https://www.iso20022.org/iso-20022-message-definitions), with older
  versions in the [messages archive](https://www.iso20022.org/catalogue-messages/iso-20022-messages-archive); or
- [Swift MyStandards](https://www2.swift.com/mystandards/), if your organization has access to the usage
  guideline it needs.

Use the **message versions that your FedNow documentation specifies**. This server does not choose versions for
you: it validates against whatever schemas you give it.

Put the `.xsd` files in one directory (subdirectories are not read). File names do not matter: each schema is
identified by its `targetNamespace`, for example `urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08`. Two files
with the same namespace are not both loaded. A file that cannot be loaded is listed with its error by
`list_schemas`; the other files still work.

Point the server at the directory with `--schemas DIR` or `FEDNOW_LINT_SCHEMAS=DIR`. Without schemas the server
still starts and lists its tools, and tells you how to add them.

## 2. Install

With Go (1.26 or newer):

```sh
go install github.com/piovani/fednow-lint-mcp/cmd/fednow-lint-mcp@latest
```

The binary goes to `$(go env GOPATH)/bin`.

Or download an archive for macOS, Linux or Windows (amd64, arm64) from the
[releases page](https://github.com/piovani/fednow-lint-mcp/releases) and check it against `checksums.txt`.

Or build the Docker image from a clone of this repository (see [Docker](#docker)).

## 3. Connect your AI client

In the examples, replace `/path/to/fednow-lint-mcp` and `/path/to/schemas` with **absolute** paths. Graphical
applications usually do not see your shell `PATH`. Client configuration formats change; if one of these does not
work, check the linked documentation.

### Claude Code

([documentation](https://code.claude.com/docs/en/mcp))

```sh
claude mcp add --scope user --transport stdio fednow-lint -- /path/to/fednow-lint-mcp --schemas /path/to/schemas
```

### Claude Desktop

([documentation](https://modelcontextprotocol.io/docs/develop/connect-local-servers))

Edit `claude_desktop_config.json` (macOS: `~/Library/Application Support/Claude/`, Windows: `%APPDATA%\Claude\`,
Linux: `~/.config/Claude/`), then restart the application.

```json
{
  "mcpServers": {
    "fednow-lint": {
      "command": "/path/to/fednow-lint-mcp",
      "args": ["--schemas", "/path/to/schemas"]
    }
  }
}
```

### OpenAI Codex CLI

([documentation](https://developers.openai.com/codex/mcp))

```sh
codex mcp add fednow-lint -- /path/to/fednow-lint-mcp --schemas /path/to/schemas
```

or in `~/.codex/config.toml`:

```toml
[mcp_servers.fednow-lint]
command = "/path/to/fednow-lint-mcp"
args = ["--schemas", "/path/to/schemas"]
```

OpenAI documents that the ChatGPT desktop app, Codex CLI and IDE extension share this configuration for the same
Codex host.

### Gemini CLI

([documentation](https://geminicli.com/docs/tools/mcp-server/))

```sh
gemini mcp add --scope user -e FEDNOW_LINT_SCHEMAS=/path/to/schemas fednow-lint /path/to/fednow-lint-mcp
```

or in `~/.gemini/settings.json`:

```json
{
  "mcpServers": {
    "fednow-lint": {
      "command": "/path/to/fednow-lint-mcp",
      "args": ["--schemas", "/path/to/schemas"]
    }
  }
}
```

The Gemini CLI documentation states that unpaid-tier and Google One users were moved to Antigravity CLI. This
server has no instructions specific to Antigravity.

### Cursor

([documentation](https://cursor.com/docs/mcp))

`~/.cursor/mcp.json` (all projects) or `.cursor/mcp.json` (one project):

```json
{
  "mcpServers": {
    "fednow-lint": {
      "type": "stdio",
      "command": "/path/to/fednow-lint-mcp",
      "args": ["--schemas", "/path/to/schemas"]
    }
  }
}
```

### VS Code

([documentation](https://code.visualstudio.com/docs/agents/reference/mcp-configuration))

`~/.copilot/mcp-config.json` (all workspaces) or `.mcp.json` at the workspace root:

```json
{
  "mcpServers": {
    "fednow-lint": {
      "type": "stdio",
      "command": "/path/to/fednow-lint-mcp",
      "args": ["--schemas", "/path/to/schemas"],
      "tools": ["*"]
    }
  }
}
```

Older setups use `.vscode/mcp.json` with a top-level `servers` key. VS Code documents that format as deprecated.

### ChatGPT

ChatGPT on the web cannot start a local stdio server. OpenAI states that
[ChatGPT connects to remote MCP servers](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt).
For a server on your own machine or network, OpenAI offers
[Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels), whose `tunnel-client` can
run a stdio command; availability depends on your plan and workspace settings. In that setup, tool calls and
results travel through OpenAI. This project has not been tested with the tunnel.

For the ChatGPT desktop app, see [OpenAI Codex CLI](#openai-codex-cli) above.

### Other clients

Configure a stdio server with the binary as the command and `--schemas /path/to/schemas` as arguments. The server
uses plain JSON Schema tool inputs and returns both text and structured content.

## Tools

All tools are read-only.

| Tool | Input | What it does |
|---|---|---|
| `validate_message` | `xml` (string) | Validates a message passed as text. |
| `validate_file` | `path` (string) | The server reads the file (up to 2 MiB) and validates it. The content is not returned to the model. |
| `list_schemas` | none | Lists the loaded schemas: message type, namespace, file name. |

Example prompts: "Validate the file /path/to/payment.xml with fednow-lint", or "Which schemas does fednow-lint
have loaded?"

### Result

A message whose version has no loaded schema:

```json
{
  "iso20022_valid": false,
  "fednow_rules_checked": false,
  "message_types": [],
  "envelope_checked": true,
  "issues": [
    {
      "code": "UNKNOWN_SCHEMA",
      "path": "/Document",
      "line": 2,
      "message": "no schema is loaded for pacs.008.001.99"
    }
  ],
  "truncated": false,
  "notice": "Checked against ISO 20022 XSD schemas only. FedNow-specific rules were NOT checked: a message that passes here can still be rejected by the FedNow Service. Not affiliated with or endorsed by the Federal Reserve."
}
```

`path`, `line` and `code` locate the problem. At most 100 issues are returned; `truncated` is true when there are
more. Codes include `MALFORMED_XML`, `NO_MESSAGE`, `UNKNOWN_SCHEMA` and schema violation codes from the XSD
engine.

## Command line

```sh
fednow-lint-mcp --schemas /path/to/schemas validate payment.xml status.xml
fednow-lint-mcp --schemas /path/to/schemas validate --json payment.xml
fednow-lint-mcp --version
```

| Exit code | Meaning |
|---|---|
| 0 | All files are valid against their schemas. |
| 1 | At least one file is invalid. |
| 2 | Usage or setup error: bad arguments, no schemas, unreadable file. |

## Docker

```sh
docker build -t fednow-lint-mcp .
docker run --rm -i --network none \
  -v /path/to/schemas:/schemas:ro \
  -v /path/to/messages:/messages:ro \
  fednow-lint-mcp
```

The image runs as a non-root user and reads schemas from `/schemas`, so the files must be readable by others.
`validate_file` only sees mounted files: use container paths such as `/messages/payment.xml`.

In a client configuration, the command is `docker` and the arguments are:

```json
["run", "--rm", "-i", "--network", "none", "-v", "/path/to/schemas:/schemas:ro", "-v", "/path/to/messages:/messages:ro", "fednow-lint-mcp"]
```

## Privacy

- The server makes no network calls and does not log message content. Issue messages are written not to quote
  values from the message.
- **This does not make your AI provider local.** Anything you paste into a cloud AI assistant, including XML
  passed to `validate_message`, is sent to that provider. Use synthetic data, or use `validate_file`, which
  returns only the result (element paths, line numbers, issue descriptions).
- `validate_file` cannot stop an assistant from opening the same file with its own file tools. Tell it not to, or
  restrict its access, when the file holds real data.
- `validate_file` can be asked to read any file the server process can read; its content is not returned. Use the
  Docker mounts above if you want to restrict that.

## Development

See [AGENTS.md](AGENTS.md) for the code map and commands and [CONTRIBUTING.md](CONTRIBUTING.md) for how to
contribute. Security reports: [SECURITY.md](SECURITY.md). Changes: [CHANGELOG.md](CHANGELOG.md).

## License

[Apache-2.0](LICENSE). The license covers this software only, not ISO 20022 schemas you download.
