package zako

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPMethodRouting(t *testing.T) {
	app := New()
	marker := func(label string) Handler {
		return func(*Request) Response { return Text(label) }
	}
	app.Get("/item", marker(http.MethodGet))
	app.Post("/item", marker(http.MethodPost))
	app.Put("/item", marker(http.MethodPut))
	app.Patch("/item", marker(http.MethodPatch))
	app.Delete("/item", marker(http.MethodDelete))
	app.Handle(http.MethodOptions, "/item", marker(http.MethodOptions))
	app.Handle("M-SEARCH", "/item", marker("M-SEARCH"))
	app.Handle("get", "/item", marker("get"))
	const token = "x!#$%&'*+-.^_`|~09"
	app.Handle(token, "/item", marker(token))

	server := httptest.NewServer(app)
	defer server.Close()
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, "M-SEARCH", "get", token} {
		t.Run(method, func(t *testing.T) {
			req, err := http.NewRequest(method, server.URL+"/item", nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK || string(body) != method {
				t.Errorf("response = %d, %q; want 200, %q", resp.StatusCode, body, method)
			}
		})
	}

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("m-search", "/item", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("case-mismatched method got %d, want 405", rec.Code)
	}
	var allow []string
	for _, value := range rec.Result().Header.Values("Allow") {
		for _, method := range strings.Split(value, ",") {
			allow = append(allow, strings.TrimSpace(method))
		}
	}
	want := []string{"DELETE", "GET", "HEAD", "M-SEARCH", "OPTIONS", "PATCH", "POST", "PUT", "get", token}
	slices.Sort(allow)
	slices.Sort(want)
	if !slices.Equal(allow, want) {
		t.Errorf("Allow = %q, want %q", allow, want)
	}
}

func TestExplicitHEADOnWire(t *testing.T) {
	app := New()
	var fallback, explicit, genericGET atomic.Int32
	app.Get("/fallback", func(*Request) Response {
		fallback.Add(1)
		return Text("GET fallback body")
	})
	app.Get("/explicit", func(*Request) Response {
		genericGET.Add(1)
		return Text("GET body")
	})
	app.Handle(http.MethodHead, "/explicit", func(*Request) Response {
		explicit.Add(1)
		return Text("HEAD body")
	})

	server := httptest.NewServer(app)
	defer server.Close()
	for _, path := range []string{"/fallback", "/explicit"} {
		t.Run(path, func(t *testing.T) {
			conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), 3*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := fmt.Fprintf(conn, "HEAD %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", path, server.Listener.Addr()); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(conn)
			resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodHead})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			// The HEAD response parser suppresses Body; check the remaining wire bytes.
			wire, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK || len(wire) != 0 {
				t.Errorf("HEAD status = %d; sent %d bytes after headers", resp.StatusCode, len(wire))
			}
		})
	}
	if fallback.Load() != 1 || explicit.Load() != 1 || genericGET.Load() != 0 {
		t.Errorf("fallback GET, explicit HEAD, shadowed GET calls = %d, %d, %d; want 1, 1, 0",
			fallback.Load(), explicit.Load(), genericGET.Load())
	}
}

func TestServeMuxPathPatterns(t *testing.T) {
	app := New()
	app.Handle(http.MethodGet, "/items/{id}", func(r *Request) Response { return Text(r.PathValue("id")) })
	app.Get("/items/latest", func(*Request) Response { return Text("static") })
	app.Get("/tree/", func(*Request) Response { return Text("subtree") })

	for _, tt := range []struct {
		path, body, location string
		status               int
	}{
		{"/items/a%20b", "a b", "", http.StatusOK},
		{"/items/latest", "static", "", http.StatusOK},
		{"/tree", "", "/tree/", http.StatusTemporaryRedirect},
		{"/tree/child", "subtree", "", http.StatusOK},
		{"/missing", "", "", http.StatusNotFound},
	} {
		t.Run(tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.status || rec.Header().Get("Location") != tt.location {
				t.Errorf("status/location = %d, %q; want %d, %q", rec.Code, rec.Header().Get("Location"), tt.status, tt.location)
			}
			if tt.body != "" && rec.Body.String() != tt.body {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.body)
			}
		})
	}
}

func TestRejectsInvalidMethodAndPattern(t *testing.T) {
	for _, route := range []struct{ method, pattern string }{
		{"", "/"}, {"G ET", "/"}, {"GET\t", "/"}, {"GET\n", "/"},
		{"GET\r", "/"}, {"G\x00T", "/"}, {"G\x7fT", "/"}, {"GÉT", "/"},
		{"G/ET", "/"}, {"G:ET", "/"}, {"G(ET", "/"},
		{http.MethodGet, "GET /"}, {http.MethodGet, "example.com/"},
		{http.MethodGet, " /"}, {http.MethodGet, "/{"},
	} {
		t.Run(fmt.Sprintf("%q %q", route.method, route.pattern), func(t *testing.T) {
			mustRejectRoute(t, func() { New().Handle(route.method, route.pattern, showMethod) })
			mustRejectRoute(t, func() { New().HandleHTTP(route.method, route.pattern, http.NotFoundHandler()) })
		})
	}
}

func TestCrossBoundaryRegistrationConflicts(t *testing.T) {
	app := New()
	app.HandleHTTP(http.MethodPost, "/items/{id}", http.NotFoundHandler())
	mustRejectRoute(t, func() { app.Post("/items/{id}", showMethod) })
	app.Get("/items/{id}", showMethod)
	mustRejectRoute(t, func() { app.HandleHTTP(http.MethodGet, "/items/{name}", http.NotFoundHandler()) })

	app.Put("/items/{id}/summary", showMethod)
	mustRejectRoute(t, func() {
		app.HandleHTTP(http.MethodPut, "/items/latest/{part}", http.NotFoundHandler())
	})
}

func TestNilHandlerRegistration(t *testing.T) {
	mustRejectRoute(t, func() { New().Handle(http.MethodHead, "/", nil) })
	mustRejectRoute(t, func() { New().HandleHTTP(http.MethodGet, "/", nil) })
	mustRejectRoute(t, func() { New().HandleHTTP(http.MethodGet, "/", http.HandlerFunc(nil)) })

	var handler *nilReceiverHandler
	app := New()
	app.HandleHTTP(http.MethodGet, "/", handler)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Errorf("callable nil receiver returned %d, want 204", rec.Code)
	}
}

func TestManagedMethodsKeepResponseProtection(t *testing.T) {
	app := New()
	body := strings.Repeat("x", (1<<20)+1)
	oversize := func(*Request) Response { return Text(body) }
	app.Post("/item", oversize)
	app.Put("/item", func(*Request) Response { return Text("private\xff") })
	app.Patch("/item", func(*Request) Response { panic("private detail") })
	app.Delete("/item", func(*Request) Response { return Response{} })
	app.Handle(http.MethodOptions, "/item", oversize)
	app.Handle("ABORT", "/item", func(*Request) Response { panic(http.ErrAbortHandler) })

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			writer := &trackingWriter{header: make(http.Header)}
			app.ServeHTTP(writer, httptest.NewRequest(method, "/item", nil))
			if !slices.Equal(writer.statuses, []int{http.StatusInternalServerError}) ||
				writer.body.String() != "Internal Server Error\n" ||
				writer.committedHeader.Get("Content-Type") != "text/plain; charset=utf-8" ||
				writer.committedHeader.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("statuses = %v, headers = %v, body length = %d; want a single generic 500",
					writer.statuses, writer.committedHeader, writer.body.Len())
			}
		})
	}

	t.Run("abort sentinel", func(t *testing.T) {
		writer := &trackingWriter{header: make(http.Header)}
		defer assertAborted(t, writer)
		app.ServeHTTP(writer, httptest.NewRequest("ABORT", "/item", nil))
	})
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		app.Post("/cancel", func(*Request) Response {
			cancel()
			return Text("must not be written")
		})
		writer := &trackingWriter{header: make(http.Header)}
		defer assertAborted(t, writer)
		app.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/cancel", nil).WithContext(ctx))
	})
}

func TestMixedHandlersKeepTheirOwnContracts(t *testing.T) {
	app := New()
	body := "\xff" + strings.Repeat("x", 1<<20)
	app.Post("/item/{id}", func(r *Request) Response { return Text(r.PathValue("id")) })
	app.HandleHTTP(http.MethodGet, "/item/{id}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Request", r.PathValue("id")+" "+r.Header.Get("X-Echo"))
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, body)
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/item/raw", nil)
	req.Header.Set("X-Echo", "input")
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || rec.Body.String() != body ||
		rec.Header().Get("Content-Type") != "application/octet-stream" ||
		rec.Header().Get("X-Content-Type-Options") != "" || rec.Header().Get("X-Request") != "raw input" {
		t.Errorf("raw response = %d, %v, %d bytes", rec.Code, rec.Header(), rec.Body.Len())
	}

	var requests sync.WaitGroup
	for i := range 12 {
		id := fmt.Sprint(i)
		requests.Go(func() {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/item/"+id, nil))
			if rec.Code != http.StatusOK || rec.Body.String() != id || rec.Header().Get("X-Request") != "" ||
				rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("managed response for %s = %d, %v, %q", id, rec.Code, rec.Header(), rec.Body.String())
			}
		})
		requests.Go(func() {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/item/"+id, nil))
			if rec.Code != http.StatusAccepted || rec.Header().Get("X-Request") != id+" " ||
				rec.Header().Get("X-Content-Type-Options") != "" {
				t.Errorf("raw response for %s = %d, %v", id, rec.Code, rec.Header())
			}
		})
	}
	requests.Wait()

	app.HandleHTTP(http.MethodGet, "/panic", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("raw panic")
	}))
	writer := &trackingWriter{header: make(http.Header)}
	defer func() {
		if got := recover(); got != "raw panic" || len(writer.statuses) != 0 || writer.writes != 0 {
			t.Errorf("panic = %v, statuses = %v, writes = %d; want raw panic with no commit", got, writer.statuses, writer.writes)
		}
	}()
	app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/panic", nil))
}

func showMethod(r *Request) Response { return Text(r.Method()) }

func mustRejectRoute(t *testing.T, register func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("registration did not panic")
		}
	}()
	register()
}

func assertAborted(t *testing.T, writer *trackingWriter) {
	t.Helper()
	if got := recover(); got != http.ErrAbortHandler || len(writer.statuses) != 0 || writer.writes != 0 {
		t.Errorf("panic = %v, statuses = %v, writes = %d; want ErrAbortHandler with no commit", got, writer.statuses, writer.writes)
	}
}

type nilReceiverHandler struct{}

func (*nilReceiverHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
