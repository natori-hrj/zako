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
`MaxHeaderBytes` is 1 MiB. These are `net/http` settings: they do not impose
request body size, handler execution time, concurrency, or memory limits.
Zako does not impose an incoming body size limit.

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
