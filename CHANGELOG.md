# Changelog

## 0.1.0

First version.

- MCP server over stdio with the read-only tools `validate_message`, `validate_file` and `list_schemas`.
- ISO 20022 XSD validation against 25 bundled official schemas, or your own. FedNow rules are not checked.
- `validate` command for scripts and CI.
- Release binaries for macOS, Linux and Windows (amd64, arm64) and a Dockerfile.
- Binaries and the Docker image include the licenses of the software compiled into them.
- XML that is not well-formed is rejected, including cases the Go XML decoder lets through.
- Results stay small for hostile input: schemas are listed once, and long names and paths are shortened.
- `--help` and `--version` cannot be combined with `validate`, and a file name cannot act as a flag.
- A FIFO or other special file in the schema directory is rejected instead of blocking.
- An MCP message over 16 MiB gets an error and the server keeps running.
- An empty `--schemas` is an error, and control characters in file names are escaped in reports.
