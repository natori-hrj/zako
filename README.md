# zako
The world's weakest web framework.  
Everything is a joke.  
Except security.   
Work in progress.  
Stay Weak.  
Stay secure.

## Go routing

The Go module is `github.com/natori-hrj/zako/go`.

- Create a `*zako.Zako` with `zako.New()` before use. The zero value is not ready
  to use.
- Register a managed handler (`func(*zako.Request) zako.Response`) with `Get`,
  `Post`, `Put`, `Patch`, or `Delete`. Use `Handle(method, path, handler)` for
  explicit `HEAD`, `OPTIONS`, or any other valid HTTP method token. Method names
  are case-sensitive.
- Both managed and standard handlers use [`http.ServeMux`](https://pkg.go.dev/net/http#ServeMux).
  Supply a path pattern starting with `/`, without a host or method prefix.
  Wildcards, trailing slashes, and precedence follow the standard mux rules.
  Invalid or conflicting routes panic when registered.
- Use `app` as an `http.Handler`, for example as the `Handler` of an
  `http.Server`. The handler returns a response and Zako writes it.

```go
app := zako.New()
app.Get("/hello", func(r *zako.Request) zako.Response {
    return zako.Text("hello, zako!")
})
```

`Text` sends UTF-8 plain text with `X-Content-Type-Options: nosniff`. Invalid
UTF-8, text larger than 1 MiB, and a zero-value `Response` produce a generic
`500 Internal Server Error`.

A GET route also matches HEAD unless a more specific explicit HEAD route
matches. When served over HTTP, a HEAD response has no body.
For example, with only `/hello` registered, `GET /unknown` returns
`404 Not Found`, and `POST /hello` returns `405 Method Not Allowed` with `GET`
and `HEAD` in the `Allow` header.

Use `HandleHTTP` to register a standard `http.Handler`. To migrate an older
`Get` call with a standard handler, use `app.HandleHTTP(http.MethodGet, path, h)`.
Wrap bare functions with `http.HandlerFunc`:

```go
app.HandleHTTP(http.MethodGet, "/legacy", http.HandlerFunc(
    func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusNoContent)
    },
))
```

Standard handlers own their response. Zako does not apply its managed `Text`
limits, content type, `nosniff`, or panic recovery to them. Registration
rejects nil interfaces and nil `http.HandlerFunc` values. For other typed nil
handlers, the caller must ensure `ServeHTTP` works on the nil receiver.

## Managed responses

```go
type greeting struct {
    Name string `json:"name"`
}

app.Post("/greeting", func(r *zako.Request) zako.Response {
    input, err := zako.ReadJSON[greeting](r)
    if err != nil {
        return zako.Failure(err)
    }
    return zako.JSON(input).WithStatus(http.StatusCreated).
        WithHeader("Cache-Control", "no-store")
})
app.Delete("/greeting", func(r *zako.Request) zako.Response {
    return zako.Empty(http.StatusNoContent)
})
```

`JSON` uses Go's `encoding/json/v2` and defaults to `200`, `application/json`
and `nosniff`. Nil interfaces and pointers encode as `null`; nil and empty
ordinary maps and slices encode as objects and arrays, respectively. Response
`null` is allowed independently of `ReadJSON`'s input rule.

`Text` and `JSON` limit the outgoing body to **1 MiB** of encoded bytes. JSON
is serialized before commitment, only when needed. Invalid UTF-8, unsupported
values, default numeric encodings of NaN or infinity, cycles, and failed or
invalid custom marshaling produce a generic `500` without a partial body or
the rejected response's headers. This size check does not limit the memory
or time used by serialization. A JSON response retains its input for each
serialization, without deep-copying maps, slices or pointers; callers must
keep referenced data and custom marshalers safe for concurrent use.

Final statuses must be `200`–`599`. Use `Empty` for `204`, `205` and `304`;
even `Text("")` is a body-bearing response. `Empty` sends no body or
`Content-Type`, keeps `nosniff`, and leaves `Content-Length` to `net/http`.
HEAD body suppression is handled by `net/http`. `Failure` keeps its
classified status; attempting to change it makes that response invalid.

`WithStatus` and `WithHeader` derive independent responses. `WithHeader` sets
one field value, replacing a previous value for that field irrespective of
name case. Names must be ASCII HTTP tokens. Values allow spaces, horizontal
tabs, visible ASCII, and bytes `0x80`–`0xff`; other controls and DEL are
invalid. The following names are reserved, case-insensitively:

- Representation and server metadata: `Content-Type`, `Content-Encoding`,
  `X-Content-Type-Options`, `Date`.
- Framing and connection control: `Content-Length`, `Transfer-Encoding`,
  `Connection`, `Trailer`, `Upgrade`, `Keep-Alive`, `Proxy-Connection`, `TE`,
  `HTTP2-Settings`.

Invalid modifiers produce a generic `500` even after further modification.
Syntactic checks do not enforce application policies for fields such as
cookies, CORS or authentication. A sticky request-body failure replaces the
returned managed response before JSON serialization and discards its custom
headers. `HandleHTTP` has no managed response validation or size limit.

## Managed request input

`r.Query()` returns newly parsed `url.Values`, preserving repeated keys. An
invalid query returns an error and no partial values; return `zako.Failure(err)`
to send a generic `400`. An ignored query error does not affect the response.
`r.HeaderValues(name)` returns a copy of all values, or `nil` if absent. Header
values, including forwarding headers, are not trusted identity information.

```go
app.Post("/text", func(r *zako.Request) zako.Response {
    body, err := r.ReadBody()
    if err != nil {
        return zako.Failure(err)
    }
    return zako.Text(fmt.Sprintf("received %d bytes", len(body)))
})

type greeting struct {
    Name string `json:"name"`
}
app.Post("/greeting", func(r *zako.Request) zako.Response {
    input, err := zako.ReadJSON[greeting](r)
    if err != nil {
        return zako.Failure(err)
    }
    return zako.Text("hello, " + input.Name)
})
```

`ReadBody` and `ReadJSON` share one attempt per request, including across
copies of `Request`. The body limit is **1 MiB**; the reader consumes at most
one extra byte to detect overflow. `Content-Encoding` must be absent or one
`identity` value; empty, repeated, comma-separated and compressed encodings are
rejected. Use `Request` only during the handler call. Concurrent attempts do
not read twice, and the handler must wait for all calls before returning.

`ReadJSON` requires exactly one `Content-Type: application/json` header, with
no parameters or one `charset=UTF-8` parameter. It checks media type and
encoding, then body size, then JSON. It uses Go's `encoding/json/v2` to reject
top-level `null`, invalid UTF-8, duplicates and trailing data. Ordinary structs
reject unknown members and match names case-sensitively. Maps, custom
decoders and struct tag overrides do not have the same schema guarantees.
Decoding errors return the zero value; required fields and business validation
are the application's responsibility.

`Failure` sends generic text without error details. Invalid input is `400`,
body overflow `413`, unsupported media or encoding `415`, and identifiable
read timeouts with a live request `408`. Internal, unknown and nil errors
produce `500`. JSON conversion errors without identifiable public error
information also produce `500`. An actual request cancellation aborts the response.
Ignoring a body or JSON failure does not allow a successful managed response:
the first read failure is retained, and a retry after a successful read is
misuse (`500`). This does not undo work the handler has already performed.
The limit applies only to these read APIs; `HandleHTTP`, unread bodies, prior
middleware reads, Go allocations and handler runtime are outside that limit.

## Run the hello example

The example uses managed startup:

```go
if err := app.Run(); err != nil {
    log.Fatal(err)
}
```

From the repository root, start the example for local learning and testing:

```sh
go -C go run ./examples/hello
```

In another terminal, run:

```sh
curl -i http://127.0.0.1:3000/hello
```

Expect `200 OK` and `hello, zako!`. Press `Ctrl+C` in the first terminal to stop
the server.

## Managed server defaults and shutdown

`Run` and `RunContext` bind only to IPv4 loopback at `127.0.0.1:3000` by default.
A bind error is returned without trying another port. The read-header, read,
write, and idle timeouts are 5s, 10s, 10s, and 60s, respectively, and
`MaxHeaderBytes` is 1 MiB. These `net/http` settings do not impose request
body size, handler execution time, concurrency, or memory limits. The managed
read API limit applies independently of server startup.

Managed startup checks the effective request Host (`r.Host`) before routing,
including for `OPTIONS *`. The defaults allow `127.0.0.1:3000` and
`localhost:3000`. Unlisted authorities receive `400 Bad Request`. Forwarding
headers do not change the decision. For an absolute-form request target,
`net/http` supplies its authority as `r.Host`. Host checking is separate from
authentication, authorization, and CSRF protection.

Use `app.RunContext(ctx)` when the caller owns cancellation. A context canceled
before startup prevents binding and returns its context error. After startup,
cancellation stops accepting connections and gives active requests up to five
seconds to finish. Clean shutdown returns `nil`; on a drain timeout the server
closes its active connections and returns the shutdown error. Hijacked
connections and application-owned goroutines are the application's responsibility.
`Run` uses the same shutdown path for interrupts and termination signals where
supported.

| Startup | Managed `Handler` | `HandleHTTP` |
| --- | --- | --- |
| `Run` / `RunContext` | Server settings, Host check, managed response protections | Server settings and Host check; the standard handler controls the response |
| Caller-owned `http.Server` | Managed response protections | Standard handler controls the response |

## Explicit external HTTP

```go
err := app.Run(zako.ListenExternalHTTP("0.0.0.0:8080", "example.com:8080"))
```

Supply one external option, an IPv4 or bracketed IPv6 literal with an explicit
port, and at least one allowed authority. Invalid options fail before binding.
An authority can be an ASCII DNS name (use ASCII IDNA labels for international
names), an IPv4 literal, or a bracketed IPv6 literal, with an optional port.
Names made only of decimal labels are rejected unless they are IPv4 literals.
Ports must be decimal 1–65535 without leading zeroes. Wildcard authorities,
IPv6 zones, and IPv4-mapped IPv6 literals are rejected. Only DNS letter case is
folded: a trailing dot, IP spelling, and an omitted versus explicit port are
significant.

This is plain HTTP. Arrange TLS separately before exposing a service over
untrusted networks, and ensure the deployment presents an explicitly allowed
authority. The application and its deployment remain responsible for access
control and incoming body size limits.
