# Security policy

## Reporting a vulnerability

Please do not open a public issue. Use GitHub private vulnerability reporting: on the repository page, open
**Security** and choose **Report a vulnerability**.

Include the version (`fednow-lint-mcp --version`), the steps to reproduce and a synthetic input. Never include
real payment data.

## Supported versions

Only the latest release receives fixes.

## What is in scope

- Crashes, hangs or excessive resource use caused by a crafted XML message or XSD.
- Message content appearing in logs, errors or results where the documentation says it does not.
- Any network access by the server.
- A message accepted as valid although it violates the loaded schema.

A message that passes here and is rejected by the FedNow Service is expected: FedNow rules are not checked.
