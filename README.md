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

The example listens only on `127.0.0.1:3000`. Its server settings are for this
example and do not guarantee production security. Configure TLS, authentication,
authorization, and request body size limits in your application as needed.
`MaxHeaderBytes` limits request headers, not the request body.
