# Zako Go API

Import path: `github.com/natori-hrj/zako/go`. From a checkout, run
`go -C go doc -all .` for the public signatures and GoDoc.

## Application and server

| API | Behavior |
| --- | --- |
| `New() *Zako` | Create an app before registering routes; the zero value is not ready to use. |
| `(*Zako).Run(options ...ServerOption) error` | Start a managed server and stop it on interrupt or SIGTERM where supported. |
| `(*Zako).RunContext(ctx context.Context, options ...ServerOption) error` | Start the same server and let the caller trigger shutdown by canceling the context. |
| `ListenExternalHTTP(addr string, allowedAuthorities ...string) ServerOption` | Opt into a different bind address and an explicit Host allowlist for plain HTTP. |
| `(*Zako).ServeHTTP(w http.ResponseWriter, r *http.Request)` | Use the app as an `http.Handler`; this does not install managed server settings or Host validation on your server. |

With no options, managed startup binds `127.0.0.1:3000` (IPv4 only), with
read-header/read/write/idle timeouts of `5s`/`10s`/`10s`/`60s` and
`MaxHeaderBytes` of `1 MiB`. Bind failure is returned without retrying on a
different address. The effective `r.Host` (including for `OPTIONS *`) must
match `127.0.0.1:3000` or `localhost:3000`; a mismatch gets a generic `400`.
Forwarding headers are ignored for this check. For an absolute-form request
target, `net/http` supplies the target's authority as `r.Host`.

A context canceled before startup prevents binding. After startup, cancellation
stops acceptance and drains active requests for up to five seconds. Clean
shutdown returns `nil`; on a drain timeout active connections are closed and an
error is returned. The app owns its goroutines and hijacked connections.

For external HTTP, supply exactly one `ListenExternalHTTP` option with a literal
IP and explicit port (for example, `0.0.0.0:8080`) and at least one authority
(for example, `example.com:8080`). Options are validated before binding. Allowed
authorities are ASCII DNS names, IPv4 literals, or bracketed IPv6 literals,
with an optional port. Ports must be decimal `1`–`65535` without leading zeroes.
Wildcard authorities, IPv6 zones and IPv4-mapped IPv6 are rejected. Names made
only of decimal labels must be IPv4 literals. Only ASCII DNS case is folded;
the IP spelling, trailing dot, and presence and value of a port must match.
See the [security boundaries](README.md#defaults-and-boundaries) before exposing
a service.

## Routing

`type Handler func(*Request) Response`. A managed handler returns its response
to Zako instead of writing to an `http.ResponseWriter`.

| API | Behavior |
| --- | --- |
| `(*Zako).Get(pattern string, h Handler)` | Register a GET route that also matches HEAD, subject to `ServeMux` precedence. |
| `(*Zako).Post(pattern string, h Handler)` | Register a POST route. |
| `(*Zako).Put(pattern string, h Handler)` | Register a PUT route. |
| `(*Zako).Patch(pattern string, h Handler)` | Register a PATCH route. |
| `(*Zako).Delete(pattern string, h Handler)` | Register a DELETE route. |
| `(*Zako).Handle(method, pathPattern string, h Handler)` | Register an exact, case-sensitive HTTP method token, such as `HEAD` or `OPTIONS`. |
| `(*Zako).HandleHTTP(method, pathPattern string, h http.Handler)` | Register a standard handler with full request and response access. It does not get managed input or output protections. |

Patterns start with `/` and must not include a host or method prefix. Both
handler types use [`http.ServeMux`](https://pkg.go.dev/net/http#ServeMux)
wildcards and precedence. Invalid or conflicting registrations panic at
registration. `HandleHTTP` rejects a nil interface or nil `http.HandlerFunc`;
other typed nil handlers must be callable with their nil receiver.

Zako requires modern `net/http.ServeMux` routing semantics. Do not set
`GODEBUG=httpmuxgo121=1`; legacy mode is outside Zako’s routing contract.

## Managed request

| API | Behavior |
| --- | --- |
| `(*Request).Context() context.Context` | Use the underlying request context, for example to stop downstream work after cancellation. |
| `(*Request).Method() string` | Read the original HTTP method. |
| `(*Request).PathValue(name string) string` | Read a named route wildcard, such as `id` on `/items/{id}`. |
| `(*Request).Query() (url.Values, error)` | Parse query values, retaining duplicates; return no partial values on failure. `Failure(err)` responds with `400`; ignoring a query error does not affect the response. |
| `(*Request).HeaderValues(name string) []string` | Copy field values using `net/http` lookup rules; return `nil` when absent. Header values are not trusted identity information. |
| `(*Request).ReadBody() ([]byte, error)` | Read raw body bytes up to 1 MiB; return no partial bytes on failure. |
| `ReadJSON[T any](r *Request) (T, error)` | Decode one JSON value with `encoding/json/v2`; return the zero value of `T` on failure. |

`ReadBody` and `ReadJSON` share one attempt, even across copies of `Request`.
They read at most 1 MiB plus one byte to detect overflow. `Content-Encoding`
must be absent or a single `identity` value. Use `Request` only during the
handler call and wait for outstanding calls before returning; concurrent
attempts do not consume the body twice.

`ReadJSON` requires one `Content-Type: application/json`, with no parameters or
one `charset=UTF-8` parameter. Validation checks media type/encoding, then
size, then JSON. It rejects top-level `null`, invalid UTF-8, duplicate member
names, and trailing data. Ordinary structs reject unknown members and match
names case-sensitively. Maps, custom decoders, and struct-tag overrides do
not have the same schema guarantees. Validate required fields and business
rules in your app.

If the first attempt fails, its error takes precedence even if an overlapping
retry reports misuse first or the handler returns a success response. If the
first attempt succeeds, a repeat still records misuse (`500`). The recorded
error takes precedence before response serialization. This does not undo side
effects; check errors before acting on input.

## Managed response

| API | Behavior |
| --- | --- |
| `Text(body string) Response` | UTF-8 `text/plain; charset=utf-8`, initially `200`. |
| `JSON[T any](value T) Response` | `application/json`, initially `200`. Generates JSON v2 output before each commit. Nil interfaces and pointers encode as `null`; ordinary nil maps and slices encode as `{}` and `[]`. |
| `Empty(status int) Response` | No body or `Content-Type`; use for `204`, `205`, `304`. `net/http` controls framing and HEAD body suppression. |
| `Failure(err error) Response` | Generic text and a classified status, never the supplied error text. `nil` and unclassified errors produce `500`. |
| `(Response).WithStatus(status int) Response` | Derive a response with a final status from `200` to `599`. Changing a `Failure` status or giving any body-bearing response (even `Text("")`) status `204`, `205`, or `304` is invalid. |
| `(Response).WithHeader(name, value string) Response` | Derive a response with one value for the field; replaces an existing value regardless of field-name case. |

Managed responses set `X-Content-Type-Options: nosniff`. The limit for `Text`
and encoded `JSON` is 1 MiB. Zero or invalid responses and serialization
failures return a generic `500` without carrying their custom headers or
partial body. An invalid modification cannot be repaired by later modifiers.
Deriving a response does not change its source. JSON responses do not deep-copy
referenced input: keep it and any custom marshalers safe for concurrent use.

Header names must be ASCII HTTP field-name tokens. Header values may contain
spaces, horizontal tabs, visible ASCII, and bytes `0x80`–`0xff`; other controls
and DEL are invalid. The following names are reserved, case-insensitively:

- `Content-Type`, `Content-Encoding`, `X-Content-Type-Options`, `Date`
- `Content-Length`, `Transfer-Encoding`, `Connection`, `Trailer`, `Upgrade`,
  `Keep-Alive`, `Proxy-Connection`, `TE`, `HTTP2-Settings`

Recognized errors use `400` for invalid input, `408` for identifiable read
timeouts with a live request, `413` for oversize input, or `415` for an
unsupported media type or encoding. Misuse, internal failures and unclassified
errors use `500`. A request canceled before commitment or an
`http.ErrAbortHandler` panic aborts the response. Other precommit panics give a
generic `500`; Zako cannot replace an already committed response or recover a
panic in a different goroutine.
