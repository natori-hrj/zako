package zako

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestManagedTextResponse(t *testing.T) {
	const limit = 1 << 20
	limitText := strings.Repeat("あ", limit/3) + "x"
	tests := []struct {
		name       string
		handler    Handler
		wantStatus int
		wantBody   string
	}{
		{"text", func(*Request) Response { return Text("hello, zako!") }, 200, "hello, zako!"},
		{"HTML as text", func(*Request) Response { return Text("<script>alert(1)</script>") }, 200, "<script>alert(1)</script>"},
		{"empty", func(*Request) Response { return Text("") }, 200, ""},
		{"UTF-8", func(*Request) Response { return Text("こんにちは") }, 200, "こんにちは"},
		{"invalid UTF-8", func(*Request) Response { return Text("private\xff") }, 500, "Internal Server Error\n"},
		{"at limit", func(*Request) Response { return Text(limitText) }, 200, limitText},
		{"over limit", func(*Request) Response { return Text(limitText + "y") }, 500, "Internal Server Error\n"},
		{"zero value", func(*Request) Response { return Response{} }, 500, "Internal Server Error\n"},
		{"panic", func(*Request) Response { panic("private panic detail") }, 500, "Internal Server Error\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Get("/", tt.handler)
			writer := &trackingWriter{header: make(http.Header)}
			app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))

			if !slices.Equal(writer.statuses, []int{tt.wantStatus}) {
				t.Errorf("statuses = %v, want [%d]", writer.statuses, tt.wantStatus)
			}
			if got := writer.committedHeader.Get("Content-Type"); got != "text/plain; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", got)
			}
			if got := writer.committedHeader.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if got := writer.body.String(); got != tt.wantBody {
				t.Errorf("body doesn't match expected text (got %d bytes, want %d)", len(got), len(tt.wantBody))
			}
		})
	}
}

func TestManagedRequest(t *testing.T) {
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "request")
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			app := New()
			app.Get("/hello/{name}", func(r *Request) Response {
				if r.Context() != ctx {
					t.Error("Context did not return the original request context")
				}
				if r.Method() != method {
					t.Errorf("Method = %q, want %q", r.Method(), method)
				}
				if name := r.PathValue("name"); name != "zako friend" {
					t.Errorf("PathValue = %q, want %q", name, "zako friend")
				}
				return Text("ok")
			})

			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(method, "/hello/zako%20friend", nil).WithContext(ctx))
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
		})
	}
}

func TestGetRejectsInvalidRegistration(t *testing.T) {
	handler := func(*Request) Response { return Text("ok") }
	for _, pattern := range []string{"example.com/hello", " /hello", "/hello/{", "/hello"} {
		t.Run(pattern, func(t *testing.T) {
			app := New()
			app.Get("/hello", handler)
			defer func() {
				if recover() == nil {
					t.Error("invalid or duplicate registration did not panic")
				}
			}()
			app.Get(pattern, handler)
		})
	}

	t.Run("nil handler", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("registering a nil handler did not panic")
			}
		}()
		New().Get("/", nil)
	})
}

func TestManagedResponseAbortsBeforeCommit(t *testing.T) {
	for _, reason := range []string{"ErrAbortHandler", "already canceled", "canceled by handler"} {
		t.Run(reason, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			app := New()
			app.Get("/", func(*Request) Response {
				switch reason {
				case "ErrAbortHandler":
					panic(http.ErrAbortHandler)
				case "already canceled":
					t.Error("a canceled request reached the handler")
				default:
					cancel()
				}
				return Text("must not be written")
			})
			if reason == "already canceled" {
				cancel()
			}

			writer := &trackingWriter{header: make(http.Header)}
			defer func() {
				if got := recover(); got != http.ErrAbortHandler {
					t.Errorf("panic = %v, want http.ErrAbortHandler", got)
				}
				if len(writer.statuses) != 0 || writer.writes != 0 {
					t.Errorf("aborted response wrote statuses %v and %d bodies", writer.statuses, writer.writes)
				}
			}()
			app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
		})
	}
}

func TestManagedResponseDoesNotReplaceCommittedStatus(t *testing.T) {
	app := New()
	app.Get("/", func(*Request) Response { return Text("hello") })

	t.Run("write failure", func(t *testing.T) {
		writer := &trackingWriter{header: make(http.Header), writeError: errors.New("private write failure")}
		app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
		if !slices.Equal(writer.statuses, []int{http.StatusOK}) || writer.writes != 1 {
			t.Errorf("wrote statuses %v and %d bodies, want [200] and one body attempt", writer.statuses, writer.writes)
		}
	})

	t.Run("write panic", func(t *testing.T) {
		writer := &trackingWriter{header: make(http.Header), panicOnWrite: true}
		defer func() {
			if got := recover(); got != "write panic" {
				t.Errorf("panic = %v, want the original write panic", got)
			}
			if !slices.Equal(writer.statuses, []int{http.StatusOK}) || writer.writes != 1 {
				t.Errorf("wrote statuses %v and %d bodies, want [200] and one body attempt", writer.statuses, writer.writes)
			}
		}()
		app.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
	})
}

func TestManagedConcurrentRequests(t *testing.T) {
	app := New()
	app.Get("/hello/{name}", func(r *Request) Response { return Text(r.PathValue("name")) })

	var requests sync.WaitGroup
	for i := range 32 {
		requests.Go(func() {
			name := strconv.Itoa(i)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hello/"+name, nil))
			if rec.Code != http.StatusOK || rec.Body.String() != name {
				t.Errorf("request %s: response = %d, %q; want 200, %q", name, rec.Code, rec.Body.String(), name)
			}
		})
	}
	requests.Wait()
}

type trackingWriter struct {
	header          http.Header
	committedHeader http.Header
	statuses        []int
	body            strings.Builder
	writes          int
	writeError      error
	panicOnWrite    bool
}

func (w *trackingWriter) Header() http.Header { return w.header }

func (w *trackingWriter) WriteHeader(status int) {
	if len(w.statuses) == 0 {
		w.committedHeader = w.header.Clone()
	}
	w.statuses = append(w.statuses, status)
}

func (w *trackingWriter) Write(body []byte) (int, error) {
	w.writes++
	if w.panicOnWrite {
		panic("write panic")
	}
	if w.writeError != nil {
		return 0, w.writeError
	}
	return w.body.Write(body)
}
