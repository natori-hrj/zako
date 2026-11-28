# Changelog

## v0.1.0 — Draft, not released

The first release is planned for the Go module `github.com/natori-hrj/zako/go`.

### Added

- Managed handlers and responses, HTTP method routing, and compatibility with
  standard `net/http` handlers through `HandleHTTP`.
- Managed server startup with explicit opt-in for external HTTP, Host
  validation, and graceful shutdown.
- Request helpers, bounded body reading, strict JSON decoding for ordinary
  struct inputs, and sticky body-read failure handling.
- Text, JSON, empty, and generic failure responses, with status and header
  validation before response commitment.
- Hello and JSON echo examples and a [Go API guide](API.md).

### Security

- IPv4 loopback-only listener by default, an explicit authority allowlist for
  external HTTP, and no implicit trust in forwarded headers.
- Managed read and response body limits of 1 MiB, generic error responses, and
  validation of response headers, including protection of framing headers.
- Security regression tests, fuzz targets, and automated known-vulnerability
  scanning in GitHub Actions.
- [Private vulnerability reporting policy](SECURITY.md).

### Known limitations

- Only Go is implemented. There is no built-in TLS startup, authentication,
  authorization, or CSRF protection.
- There are no dedicated middleware, HTML, cookie, CORS, or proxy-trust APIs.
- Managed request limits apply when the managed readers are used. Standard
  handlers control their own I/O, and caller-owned servers do not inherit
  managed startup settings. Body limits do not bound handler time or memory,
  and sticky failures do not undo side effects.
- Runtime verification was performed on Linux. Modern
  `net/http.ServeMux` semantics are required.
