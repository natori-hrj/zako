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
- Register a route with `app.Get(path, handler)`, where `handler` is an
  `http.HandlerFunc`. Zako registers the `"GET " + path` pattern with
  [`http.ServeMux`](https://pkg.go.dev/net/http#ServeMux). Matching follows the
  standard mux rules, including wildcards and trailing slashes. Invalid or
  conflicting patterns panic at registration.
- Use `app` as an `http.Handler`, for example as the `Handler` of an
  `http.Server`. `app.ServeHTTP` delegates to the mux.

A GET route also matches HEAD. When served over HTTP, a HEAD response has no
body. For example, with only `/hello` registered, `GET /unknown` returns
`404 Not Found`, and `POST /hello` returns `405 Method Not Allowed` with `GET`
and `HEAD` in the `Allow` header.
