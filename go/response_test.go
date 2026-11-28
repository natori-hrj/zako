package zako

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestManagedResponseStatusAndHeaders(t *testing.T) {
	base := JSON(map[string]int{"id": 2})
	derived := base.WithStatus(201).WithHeader("x-test", "derived")
	for _, tt := range []struct {
		name     string
		response Response
		status   int
		body     string
		media    string
		header   string
	}{
		{"base", base, 200, `{"id":2}`, "application/json", ""},
		{"derived", derived, 201, `{"id":2}`, "application/json", "derived"},
		{"empty", Empty(204), 204, "", "", ""},
		{"invalid rewrite", Text("private").WithHeader("Content-Length", "9").WithStatus(200), 500, "Internal Server Error\n", "text/plain; charset=utf-8", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Get("/", func(*Request) Response { return tt.response })
			writer := &trackingWriter{header: make(http.Header)}
			app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
			if len(writer.statuses) != 1 || writer.statuses[0] != tt.status || writer.body.String() != tt.body {
				t.Fatalf("got statuses %v and body %q, want [%d] and %q", writer.statuses, writer.body.String(), tt.status, tt.body)
			}
			if writer.committedHeader.Get("Content-Type") != tt.media ||
				writer.committedHeader.Get("X-Test") != tt.header ||
				writer.committedHeader.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("unexpected headers: %v", writer.committedHeader)
			}
			if tt.name == "empty" && writer.writes != 0 {
				t.Errorf("empty response attempted %d body writes", writer.writes)
			}
		})
	}
}

func TestManagedResponseJSON(t *testing.T) {
	type record struct {
		Name string `json:"name"`
	}
	for _, tt := range []struct {
		name, body string
		response   Response
	}{
		{"struct", `{"name":"zako"}`, JSON(record{Name: "zako"})},
		{"map", `{"name":"zako"}`, JSON(map[string]string{"name": "zako"})},
		{"slice", `[1,2]`, JSON([]int{1, 2})},
		{"string", `"雪\n"`, JSON("雪\n")},
		{"bool", `true`, JSON(true)},
		{"number", `18446744073709551615`, JSON(uint64(math.MaxUint64))},
		{"finite float", `1.25`, JSON(1.25)},
		{"nil interface", `null`, JSON[any](nil)},
		{"nil pointer", `null`, JSON((*record)(nil))},
		{"nil map", `{}`, JSON(map[string]int(nil))},
		{"nil slice", `[]`, JSON([]int(nil))},
		{"empty map", `{}`, JSON(map[string]int{})},
		{"empty slice", `[]`, JSON([]int{})},
		{"custom", `{"ok":true}`, JSON(marshalResponse(func() ([]byte, error) {
			return []byte(` {"ok": true} `), nil
		}))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := serveResponse(tt.response)
			if !slices.Equal(w.statuses, []int{200}) || w.writes != 1 || w.body.String() != tt.body ||
				w.committedHeader.Get("Content-Type") != "application/json" ||
				w.committedHeader.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("statuses=%v body=%q headers=%v", w.statuses, w.body.String(), w.committedHeader)
			}
		})
	}
}

type marshalResponse func() ([]byte, error)

func (m marshalResponse) MarshalJSON() ([]byte, error) { return m() }

func TestManagedResponseJSONFailure(t *testing.T) {
	type node struct {
		Next *node
	}
	cyclic := &node{}
	cyclic.Next = cyclic
	for _, tt := range []struct {
		name     string
		response Response
	}{
		{"unsupported", JSON(struct {
			Name string
			Ch   chan int
		}{Name: "private", Ch: make(chan int)})},
		{"invalid UTF-8", JSON("private\xff")},
		{"NaN", JSON(math.NaN())},
		{"Infinity", JSON(math.Inf(1))},
		{"cycle", JSON(cyclic)},
		{"custom error", JSON(marshalResponse(func() ([]byte, error) {
			return []byte(`"private"`), errors.New("private error")
		}))},
		{"custom panic", JSON(marshalResponse(func() ([]byte, error) {
			panic("private panic")
		}))},
		{"custom malformed", JSON(marshalResponse(func() ([]byte, error) {
			return []byte(`{"private":`), nil
		}))},
		{"custom multiple values", JSON(marshalResponse(func() ([]byte, error) {
			return []byte(`"private" "data"`), nil
		}))},
		{"custom duplicate keys", JSON(marshalResponse(func() ([]byte, error) {
			return []byte(`{"a":"private","a":"data"}`), nil
		}))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertInvalidResponse(t, tt.response.WithStatus(201).WithHeader("X-Test", "private"))
		})
	}
}

func TestManagedResponseByteLimit(t *testing.T) {
	const limit = 1 << 20
	for _, size := range []int{limit - 1, limit, limit + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			// A newline is two bytes after JSON escaping, in addition to quotes.
			text := Text(strings.Repeat("x", size))
			json := JSON(strings.Repeat("x", size-4) + "\n")
			for _, response := range []Response{text, json} {
				if size > limit {
					assertInvalidResponse(t, response.WithHeader("X-Test", "private"))
					continue
				}
				w := serveResponse(response)
				if !slices.Equal(w.statuses, []int{200}) || w.body.Len() != size {
					t.Errorf("statuses=%v body len=%d; want 200 and %d", w.statuses, w.body.Len(), size)
				}
			}
		})
	}
}

func TestManagedResponseInvalidModifiers(t *testing.T) {
	for _, status := range []int{-1, 0, 99, 100, 103, 199, 600, 1000} {
		assertInvalidResponse(t, Empty(status).WithStatus(200))
		assertInvalidResponse(t, Text("private").WithStatus(status).WithHeader("X-Test", "private"))
	}
	for _, status := range []int{204, 205, 304} {
		assertInvalidResponse(t, Text("").WithStatus(status).WithStatus(201))
		assertInvalidResponse(t, JSON("private").WithStatus(status))
	}
	for _, status := range []int{200, 201, 302, 418, 599} {
		w := serveResponse(Text("ok").WithStatus(status))
		if !slices.Equal(w.statuses, []int{status}) || w.body.String() != "ok" {
			t.Errorf("statuses=%v body=%q; want %d and ok", w.statuses, w.body.String(), status)
		}
	}
	assertInvalidResponse(t, Response{}.WithStatus(201).WithHeader("X-Test", "private"))
	assertInvalidResponse(t, Failure(inputError(400)).WithStatus(200))
	assertInvalidResponse(t, Failure(inputError(400)).WithStatus(422))
	w := serveResponse(Failure(inputError(400)).WithStatus(400).WithHeader("X-Reason", "bad request"))
	if !slices.Equal(w.statuses, []int{400}) || w.body.String() != "Bad Request\n" ||
		w.committedHeader.Get("X-Reason") != "bad request" {
		t.Errorf("explicit failure: statuses=%v body=%q headers=%v", w.statuses, w.body.String(), w.committedHeader)
	}
}

func TestManagedResponseHeaderValidation(t *testing.T) {
	for _, name := range []string{
		"", "X Test", "\tX-Test", "X-Tést", "X-Test\n", "X-\x00Test", "X-Test:",
		"X-Test[", "X-Test,Another", "Trailer:X-Late",
		"cOnTeNt-TyPe", "CONTENT-ENCODING", "X-content-type-options", "dAtE",
		"Content-Length", "TRANSFER-encoding", "CONNECTION", "tRaIlEr", "Upgrade", "keep-alive",
		"Proxy-Connection", "tE", "HTTP2-Settings",
	} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			assertInvalidResponse(t, Text("private").
				WithHeader("X-Test", "private").WithHeader(name, "1").WithHeader("X-Test", "still private"))
		})
	}
	for _, value := range []string{"one\r\ntwo", "one\n", "one\r", "one\x00", "one\x1f", "one\x7f"} {
		assertInvalidResponse(t, Text("private").WithHeader("X-Test", value).WithHeader("X-Test", "valid"))
	}
	w := serveResponse(Text("ok").WithHeader("x-test", "first").WithHeader("X-TEST", "a\tb \xe9").
		WithHeader("X-Empty", "").WithHeader("Cache-Control", "no-store"))
	if !slices.Equal(w.statuses, []int{200}) || !slices.Equal(w.committedHeader.Values("X-Test"), []string{"a\tb \xe9"}) ||
		!slices.Equal(w.committedHeader.Values("X-Empty"), []string{""}) ||
		w.committedHeader.Get("Cache-Control") != "no-store" {
		t.Errorf("statuses=%v headers=%v", w.statuses, w.committedHeader)
	}
}

func TestManagedResponseConcurrentDerivation(t *testing.T) {
	base := JSON(map[string]int{"shared": 1}).WithHeader("X-Test", "base")
	app := New()
	app.Get("/{id}", func(r *Request) Response {
		if r.PathValue("id") == "base" {
			return base
		}
		status := http.StatusCreated
		if r.PathValue("id") == "other" {
			status = http.StatusAccepted
		}
		return base.WithStatus(status).WithHeader("X-Test", r.PathValue("id"))
	})
	var requests sync.WaitGroup
	for range 20 {
		for path, status := range map[string]int{"base": 200, "new": 201, "other": 202} {
			requests.Go(func() {
				w := httptest.NewRecorder()
				app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+path, nil))
				if w.Code != status || w.Body.String() != `{"shared":1}` || w.Header().Get("X-Test") != path {
					t.Errorf("%s: status=%d body=%q headers=%v", path, w.Code, w.Body, w.Header())
				}
			})
		}
	}
	requests.Wait()
}

func TestManagedResponseJSONSerializesOnEachUse(t *testing.T) {
	input := map[string]int{"value": 0}
	response := JSON(input)
	for _, value := range []int{1, 2} {
		input["value"] = value
		w := serveResponse(response)
		want := fmt.Sprintf(`{"value":%d}`, value)
		if !slices.Equal(w.statuses, []int{200}) || w.body.String() != want {
			t.Errorf("statuses=%v body=%q; want 200 and %q", w.statuses, w.body.String(), want)
		}
	}
}

type unsetAsResponseError struct{}

func (unsetAsResponseError) Error() string { return "private error" }
func (unsetAsResponseError) As(any) bool   { return true }

func TestManagedResponseRejectsUnsetFailureStatus(t *testing.T) {
	assertInvalidResponse(t, Failure(unsetAsResponseError{}))
}

func TestManagedResponseStickyFailureSkipsJSON(t *testing.T) {
	for _, tt := range []struct {
		name     string
		response Response
	}{
		{"JSON", JSON(marshalResponse(func() ([]byte, error) {
			t.Error("sticky failure ran JSON marshaler")
			return []byte(`null`), nil
		}))},
		{"text", Text("private")},
		{"empty", Empty(204)},
		{"status", Text("private").WithStatus(201)},
		{"headers", JSON("private").WithHeader("X-Test", "private")},
		{"failure", Failure(nil).WithHeader("X-Test", "private")},
		{"invalid", Response{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Post("/", func(r *Request) Response {
				_, _ = r.ReadBody()
				return tt.response
			})
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
			w := &trackingWriter{header: make(http.Header)}
			app.ServeHTTP(w, req)
			if !slices.Equal(w.statuses, []int{413}) || w.writes != 1 ||
				w.body.String() != http.StatusText(413)+"\n" || w.committedHeader.Get("X-Test") != "" {
				t.Errorf("statuses=%v writes=%d body=%q headers=%v", w.statuses, w.writes, w.body.String(), w.committedHeader)
			}
		})
	}
}

func TestManagedResponseJSONCommitment(t *testing.T) {
	for _, stage := range []string{"canceled before handler", "canceled before marshal", "canceled during marshal", "abort in marshal", "write error"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			app := New()
			writer := &trackingWriter{header: make(http.Header)}
			app.Get("/", func(*Request) Response {
				switch stage {
				case "canceled before handler":
					t.Error("canceled request reached handler")
				case "canceled before marshal":
					cancel()
				}
				return JSON(marshalResponse(func() ([]byte, error) {
					if len(writer.statuses) != 0 || len(writer.header) != 0 {
						t.Error("marshaler ran after commit or response header write")
					}
					switch stage {
					case "canceled before handler", "canceled before marshal":
						t.Error("canceled request ran marshaler")
					case "canceled during marshal":
						cancel()
					case "abort in marshal":
						panic(http.ErrAbortHandler)
					}
					return []byte(`{"ok":true}`), nil
				})).WithStatus(201).WithHeader("X-Test", "valid")
			})
			if stage == "canceled before handler" {
				cancel()
			}
			if stage == "write error" {
				writer.writeError = errors.New("private write error")
			} else {
				defer assertAborted(t, writer)
			}
			app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
			if !slices.Equal(writer.statuses, []int{201}) || writer.writes != 1 {
				t.Errorf("committed %v and %d writes", writer.statuses, writer.writes)
			}
		})
	}
}

func TestManagedResponseOnWire(t *testing.T) {
	app := New()
	for _, status := range []int{204, 205, 304} {
		app.Get(fmt.Sprintf("/empty/%d", status), func(*Request) Response { return Empty(status) })
	}
	app.Get("/json", func(*Request) Response {
		return JSON(map[string]int{"id": 2}).WithHeader("X-Test", "managed")
	})
	app.HandleHTTP(http.MethodGet, "/raw", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(202)
		_, _ = io.WriteString(w, strings.Repeat("x", (1<<20)+1))
	}))
	server := httptest.NewServer(app)
	defer server.Close()
	for _, tt := range []struct {
		method, path, media, length string
		status                      int
	}{
		{"GET", "/empty/204", "", "", 204},
		{"GET", "/empty/205", "", "0", 205},
		{"GET", "/empty/304", "", "", 304},
		{"HEAD", "/json", "application/json", "8", 200},
	} {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			conn := dialTestServer(t, server.Listener.Addr().String())
			defer conn.Close()
			if _, err := fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n", tt.method, tt.path); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(conn)
			resp, err := http.ReadResponse(reader, &http.Request{Method: tt.method})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(reader)
			if err != nil || len(body) != 0 || resp.StatusCode != tt.status ||
				resp.Header.Get("Content-Type") != tt.media || resp.Header.Get("Content-Length") != tt.length ||
				resp.Header.Get("X-Content-Type-Options") != "nosniff" || len(resp.TransferEncoding) != 0 {
				t.Errorf("status=%d body=%q headers=%v transfer=%v err=%v", resp.StatusCode, body, resp.Header, resp.TransferEncoding, err)
			}
		})
	}
	resp, err := server.Client().Get(server.URL + "/raw")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil || n != (1<<20)+1 || resp.StatusCode != 202 ||
		resp.Header.Get("Content-Type") != "application/octet-stream" || resp.Header.Get("X-Content-Type-Options") != "" {
		t.Errorf("standard response: status=%d n=%d headers=%v err=%v", resp.StatusCode, n, resp.Header, err)
	}
}

func serveResponse(response Response) *trackingWriter {
	app := New()
	app.Get("/", func(*Request) Response { return response })
	w := &trackingWriter{header: make(http.Header)}
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	return w
}

func assertInvalidResponse(t *testing.T, response Response) {
	t.Helper()
	w := serveResponse(response)
	if !slices.Equal(w.statuses, []int{500}) || w.writes != 1 || w.body.String() != "Internal Server Error\n" ||
		!slices.Equal(w.committedHeader.Values("Content-Type"), []string{"text/plain; charset=utf-8"}) ||
		w.committedHeader.Get("X-Content-Type-Options") != "nosniff" || len(w.committedHeader) != 2 {
		t.Errorf("statuses=%v writes=%d body=%q headers=%v", w.statuses, w.writes, w.body.String(), w.committedHeader)
	}
}
