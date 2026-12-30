# Contributing

Issues and pull requests are welcome.

## Before you open an issue

- Do not attach real payment data or customer information. Reproduce with synthetic values.
- Do not attach usage-guideline schemas from Swift MyStandards or the Federal Reserve. Name the message type and
  version, or reproduce with a small schema you wrote yourself. Bundled schemas must stay unmodified.

## Scope

This project validates ISO 20022 XSD structure only. FedNow business rules and usage guidelines are out of scope
for this version; please open an issue to discuss before working on them.

## Pull requests

1. Work on a feature branch.
2. Add a test that fails without your change.
3. Run `go vet ./...`, `go test -race ./...` and `golangci-lint run`. Install `xmllint` so the comparison tests run.
4. Write commit messages in English, one imperative line.

See [AGENTS.md](AGENTS.md) for the code map and project rules. Contributions are accepted under the
[Apache-2.0 license](LICENSE).

After adding or updating a dependency, run `scripts/third-party-licenses.sh` and commit the result.
