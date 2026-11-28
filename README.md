# Zako

**The World's Weakest Web Framework.**

Everything is a joke. Except security.

Be a zako. Not a security incident.

Zako is a small web framework with a straightforward path from request to
response. The Go implementation has no external dependencies. The repository
can host implementations in other languages, but **only Go is available today**.
This guide targets the first Go release, v0.1.0. See the
[changelog](CHANGELOG.md) and [MIT license](LICENSE).

## Quick start

Requires **Go 1.27.2 or later**. Use the latest security-patched version in a
[supported Go series](https://go.dev/doc/devel/release#policy).

To use the tagged release, run this from your Go module:

```sh
go get github.com/natori-hrj/zako/go@v0.1.0
```

Save the hello program below as `main.go` and run `go run .`.

### Run hello from a checkout

From the root of a checkout, run:

```sh
go -C go run ./examples/hello
```

In another terminal:

```sh
curl -i http://127.0.0.1:3000/hello
```

Expect `200 OK` and `hello, zako!`. Press **Ctrl+C** in the server terminal to
stop it. Here's the complete [hello program](go/examples/hello/main.go):

```go
package main

import (
	"log"

	zako "github.com/natori-hrj/zako/go"
)

func main() {
	app := zako.New()

	app.Get("/hello", func(r *zako.Request) zako.Response {
		return zako.Text("hello, zako!")
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
```

## Try a JSON API

Stop hello first: both examples use the same port. From the repository root,
run the [JSON echo example](go/examples/json/main.go):

```sh
go -C go run ./examples/json
```

In another terminal, try these requests:

```sh
# 200: echoes {"text":"stay weak"} without storing anything
curl -i -H 'Content-Type: application/json' -d '{"text":"stay weak"}' http://127.0.0.1:3000/echo

# 400: malformed JSON
curl -i -H 'Content-Type: application/json' -d '{"text":' http://127.0.0.1:3000/echo

# 400: unknown member
curl -i -H 'Content-Type: application/json' -d '{"text":"hi","extra":true}' http://127.0.0.1:3000/echo

# 413: 1 MiB plus one byte; the body limit is checked before JSON syntax
head -c 1048577 /dev/zero | tr '\000' 'x' | curl -i -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:3000/echo

# 415: wrong media type
curl -i -H 'Content-Type: text/plain' -d '{"text":"hi"}' http://127.0.0.1:3000/echo
```

Press **Ctrl+C** to stop the example.

## Defaults and boundaries

- **Managed startup:** `Run` and `RunContext` default to IPv4 loopback
  (`127.0.0.1:3000`), with a Host allowlist and no implicit trust in forwarding
  headers. Read-header, read, write, and idle timeouts are **5s, 10s, 10s, and
  60s**, with `MaxHeaderBytes` set to **1 MiB** and a **5s** graceful drain.
- **Managed input:** `ReadBody` and strict `ReadJSON` share one consumption
  attempt and a **1 MiB** limit. A recorded body failure takes precedence over
  the returned response.
- **Managed output:** `Text` and `JSON` have a **1 MiB** encoded-body limit.
  Zako controls content type and `nosniff`, reserves framing headers, and
  validates responses before commitment. Errors are generic.

| Server | Managed `Handler` | Standard handler via `HandleHTTP` |
| --- | --- | --- |
| `Run` / `RunContext` | Server defaults and Host check; managed input and response protections | Server defaults and Host check; standard handler owns I/O |
| Your `http.Server` | Your server settings and Host policy; managed input and response protections | Your server settings and Host policy; standard handler owns I/O |

Host checking does not authenticate or authorize users or prevent CSRF. The
input cap only applies when using the managed readers; it does not cover unread
bodies. Byte caps do not bound handler or custom JSON processing time or memory.
A recorded failure cannot undo side effects. Explicit external HTTP is
plaintext. Your app and deployment are responsible for TLS, authentication,
authorization, CSRF, business input validation, header policies, and load
controls.

See the [Go API guide](API.md) for routing, request, response, and server
contracts. Report vulnerabilities through the channel in [SECURITY.md](SECURITY.md).

Stay weak. Stay secure.
