# Publishing

Manual steps for the maintainer. Order matters: public repository, then release, then Glama.

## 1. Before making the repository public

- Confirm CI is green on `main`.
- Confirm the only XSD files in the history are the synthetic ones in `testdata/schemas/` and the unmodified ISO
  20022 ones in `internal/bundled/xsd/`, and that no real message was committed.

## 2. GitHub

1. Settings -> General -> Danger Zone -> Change visibility -> Public.
2. Settings -> Advanced Security (or Code security): enable **Private vulnerability reporting**
   (`SECURITY.md` relies on it).
3. Add topics on the repository page: `mcp`, `mcp-server`, `model-context-protocol`, `iso20022`, `fednow`,
   `pacs008`, `xsd-validation`, `payments`, `golang`.
4. Tag and push from an up-to-date `main`:

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

5. Wait for the `Release` workflow. Check that the release has six archives and `checksums.txt`.
6. From a clean machine or directory, check that
   `go install github.com/piovani/fednow-lint-mcp/cmd/fednow-lint-mcp@latest` works.

## 3. Glama

Sources: [MCP FAQ](https://glama.ai/mcp/faq),
[How to make a release](https://glama.ai/blog/2026-03-15-how-to-make-a-release).

1. Sign in at <https://glama.ai> with GitHub.
2. Open <https://glama.ai/mcp/servers> and click **Add MCP Server**. Give the GitHub repository URL
   `https://github.com/piovani/fednow-lint-mcp`, a name and a short description, for example:
   "Validate ISO 20022 messages (pacs.008, pacs.002, pacs.004, head.001) for FedNow integrations against the official
   XSD schemas, which are built in, locally. Schema checks only; no FedNow rules."
3. Claim the server. The repository belongs to a user account, so signing in with that account should be enough.
   `glama.json` already names `piovani` as maintainer (the FAQ requires it for organization repositories).
4. Open `https://glama.ai/mcp/servers/piovani/fednow-lint-mcp/admin/dockerfile` and configure the build spec:
   build steps, CMD arguments, environment variables schema and placeholder parameters. Glama uses this form for
   its build; do not assume it reads the repository `Dockerfile`.
   - The server must start with no arguments, no secrets and no schemas. Mark no variable as required.
   - `FEDNOW_LINT_SCHEMAS` is optional. The schemas are built into the binary; nothing needs uploading.
5. Click **Deploy** and wait for the build test to succeed: it builds the image and starts the server.
6. Click **Make Release** (or **Create Release**), enter `0.1.0` and a changelog, then
   **Create & Publish Release**. A Glama release is separate from the GitHub release.
7. Review the listing under Admin -> Listing, and the Score tab for anything still missing.

The exact fields of the Dockerfile form are only visible after signing in and were not verified.

## Later releases

Update `CHANGELOG.md`, push a new `v*` tag, then repeat Glama steps 4 to 6.
