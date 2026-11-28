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
- Register a route with `app.Get(path, handler)`, where `handler` is a
  `func(*zako.Request) zako.Response`. Zako registers the `"GET " + path` pattern with
  [`http.ServeMux`](https://pkg.go.dev/net/http#ServeMux). Matching follows the
  standard mux rules, including wildcards and trailing slashes. Patterns must
  start with `/`; invalid or conflicting patterns panic at registration.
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

A GET route also matches HEAD. When served over HTTP, a HEAD response has no
body. For example, with only `/hello` registered, `GET /unknown` returns
`404 Not Found`, and `POST /hello` returns `405 Method Not Allowed` with `GET`
and `HEAD` in the `Allow` header.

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
