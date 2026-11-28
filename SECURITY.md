# Security Policy

Everything is a joke. Except security.

This policy applies to the entire Zako repository.

## Reporting a vulnerability

GitHub Private Vulnerability Reporting is the designated reporting channel.
Use the [private reporting form](https://github.com/natori-hrj/zako/security/advisories/new)
to report security vulnerabilities. If the form is unavailable, keep the
details private. Do not post unfixed vulnerabilities in public issues, pull
requests, or discussions.

Please include:

- Affected language implementation
- Affected version or commit SHA
- Vulnerability description and steps to reproduce
- Expected and actual behavior
- Security impact
- A minimal proof of concept, if available

Redact credentials, personal information, and other sensitive data from the
report and any attachments.

Please coordinate the timing of public disclosure with the maintainers through
the private report so they have time to investigate and prepare a fix.

## Supported versions

v0.1.0 is the first public Go release. Zako does not offer long-term support
(LTS). Security investigation and fixes target the latest public Go release
and `main`. Fixes for older releases or commits are not guaranteed.

## Go security updates

For the Go implementation, use the latest patch release in a
[supported Go series](https://go.dev/doc/devel/release#policy) that meets the
minimum in `go/go.mod`. That minimum is a compatibility requirement, not a
security recommendation.
