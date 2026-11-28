package zako

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRequestStickyFailure(t *testing.T) {
	const limit = 1 << 20
	for _, tt := range []struct {
		name, body, contentType, encoding string
		read                              func(*Request) error
		want                              int
	}{
		{"body limit", strings.Repeat("x", limit+1), "", "", readBodyError, 413},
		{"JSON limit before syntax", strings.Repeat("x", limit+1), "application/json", "", readJSONError, 413},
		{"JSON media before size", strings.Repeat("x", limit+1), "text/plain", "", readJSONError, 415},
		{"bad JSON", `{"name":`, "application/json", "", readJSONError, 400},
		{"encoding", "ignored", "", "gzip", readBodyError, 415},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Post("/", func(r *Request) Response {
				copy := *r
				first := tt.read(&copy)
				if first == nil || readBodyError(r) != first || readJSONError(r) != first {
					t.Error("first error was not retained across the Request copy and both APIs")
				}
				return Text("must not commit")
			})
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			if tt.encoding != "" {
				req.Header.Set("Content-Encoding", tt.encoding)
			}
			assertRequestResponse(t, app, req, tt.want)
		})
	}
}

func readBodyError(r *Request) error {
	_, err := r.ReadBody()
	return err
}

func readJSONError(r *Request) error {
	_, err := ReadJSON[map[string]string](r)
	return err
}

func assertRequestResponse(t *testing.T, app *Zako, req *http.Request, status int) {
	t.Helper()
	w := &trackingWriter{header: make(http.Header)}
	app.ServeHTTP(w, req)
	if len(w.statuses) != 1 || w.statuses[0] != status || w.writes != 1 {
		t.Fatalf("statuses=%v writes=%d; want [%d] and one write", w.statuses, w.writes, status)
	}
	if want := http.StatusText(status) + "\n"; w.body.String() != want {
		t.Errorf("response body = %q; want %q", w.body.String(), want)
	}
	if w.committedHeader.Get("Content-Type") != "text/plain; charset=utf-8" ||
		w.committedHeader.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("unexpected error response headers: %v", w.committedHeader)
	}
}

func TestRequestQueryAndHeaders(t *testing.T) {
	app := New()
	app.Get("/query", func(r *Request) Response {
		values, err := r.Query()
		if err != nil {
			if values != nil {
				t.Errorf("partial query escaped: %v", values)
			}
			return Failure(fmt.Errorf("private query detail: %w", err))
		}
		if !slices.Equal(values["name"], []string{"one", "two words"}) {
			t.Errorf("query = %v", values)
		}
		values["name"][0] = "changed"
		values, err = r.Query()
		if err != nil || values.Get("name") != "one" {
			t.Errorf("query aliases an earlier result: %v, %v", values, err)
		}
		headers := r.HeaderValues("x-test")
		if !slices.Equal(headers, []string{"first", "second"}) || r.HeaderValues("X-Missing") != nil {
			t.Errorf("header values = %v", headers)
		}
		headers[0] = "changed"
		if got := r.HeaderValues("X-TEST"); !slices.Equal(got, []string{"first", "second"}) {
			t.Errorf("header aliases request: %v", got)
		}
		return Text("ok")
	})
	for range 2 {
		req := httptest.NewRequest(http.MethodGet, "/query?name=one&name=two+words", nil)
		req.Header["X-Test"] = []string{"first", "second"}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != 200 || req.Header.Get("X-Test") != "first" {
			t.Errorf("status=%d, original header=%v", rec.Code, req.Header)
		}
	}
	for _, query := range []string{"name=one&broken=%ZZ", "name=one;a=two"} {
		assertRequestResponse(t, app, httptest.NewRequest(http.MethodGet, "/query?"+query, nil), 400)
	}
	app.Post("/explicit", func(r *Request) Response {
		_, _ = r.Query()
		body, err := r.ReadBody()
		if err != nil {
			return Failure(err)
		}
		return Text(string(body))
	})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/explicit?broken=%ZZ", strings.NewReader("ok")))
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Errorf("ignored query error affected body contract: %d %q", rec.Code, rec.Body)
	}
}

func TestRequestBodyBoundaries(t *testing.T) {
	const limit = 1 << 20
	for _, tt := range []struct {
		name     string
		size     int
		declared int64
		readErr  error
		want     int
	}{
		{"empty", 0, 0, nil, 200},
		{"below", limit - 1, limit - 1, nil, 200},
		{"exact unknown length", limit, -1, nil, 200},
		{"one over", limit + 1, limit + 1, nil, 413},
		{"bounded even with understated length", limit + 500, 1, nil, 413},
		{"premature EOF", 3, 8, nil, 400},
		{"incomplete", 3, -1, io.ErrUnexpectedEOF, 400},
		{"timeout", 3, -1, fmt.Errorf("read: %w", os.ErrDeadlineExceeded), 408},
		{"unclassified", 3, -1, errors.New("private reader error"), 500},
		{"not an actual request cancellation", 3, -1, context.Canceled, 500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Post("/", func(r *Request) Response {
				body, err := r.ReadBody()
				if tt.want == 200 {
					if len(body) != tt.size || err != nil {
						t.Errorf("got %d bytes, err=%v", len(body), err)
					}
					return Text("ok")
				}
				if body != nil || err == nil {
					t.Errorf("failure returned %d bytes, err=%v", len(body), err)
				}
				return Failure(err)
			})
			source := &testBody{Reader: strings.NewReader(strings.Repeat("x", tt.size)), end: tt.readErr}
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.ContentLength, req.Body = tt.declared, io.NopCloser(source)
			if tt.want == 200 {
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				if rec.Code != 200 || rec.Body.String() != "ok" {
					t.Fatalf("status %d, body %q", rec.Code, rec.Body)
				}
			} else {
				assertRequestResponse(t, app, req, tt.want)
			}
			if want := min(tt.size, limit+1); source.bytes != want {
				t.Errorf("read %d bytes, want %d", source.bytes, want)
			}
		})
	}
}

type testBody struct {
	*strings.Reader
	end   error
	bytes int
}

func (r *testBody) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	r.bytes += n
	if err == io.EOF && r.end != nil {
		return n, r.end
	}
	return n, err
}

func TestRequestEncoding(t *testing.T) {
	for _, tt := range []struct {
		encoding []string
		want     int
	}{
		{nil, 200}, {[]string{" \tIDentitY\t "}, 200}, {[]string{""}, 415},
		{[]string{"gzip"}, 415}, {[]string{"identity, identity"}, 415},
		{[]string{"identity", "identity"}, 415}, {[]string{"identity", "gzip"}, 415},
	} {
		t.Run(fmt.Sprint(tt.encoding), func(t *testing.T) {
			app := New()
			app.Post("/", func(r *Request) Response {
				if _, err := r.ReadBody(); err != nil {
					return Failure(err)
				}
				return Text("ok")
			})
			source := &testBody{Reader: strings.NewReader("data")}
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.Body = io.NopCloser(source)
			req.Header["Content-Encoding"] = tt.encoding
			if tt.want == 200 {
				w := httptest.NewRecorder()
				app.ServeHTTP(w, req)
				if w.Code != 200 || source.bytes != 4 {
					t.Fatalf("status=%d read=%d", w.Code, source.bytes)
				}
			} else {
				assertRequestResponse(t, app, req, tt.want)
				if source.bytes != 0 {
					t.Errorf("rejected encoding consumed %d bytes", source.bytes)
				}
			}
		})
	}
}

func TestRequestSingleConsumption(t *testing.T) {
	for _, first := range []string{"body", "json"} {
		for _, second := range []string{"body", "json"} {
			t.Run(first+" then "+second, func(t *testing.T) {
				app := New()
				app.Post("/", func(r *Request) Response {
					read := map[string]func(*Request) error{"body": readBodyError, "json": readJSONError}
					if err := read[first](r); err != nil {
						t.Errorf("first read failed: %v", err)
					}
					copy := *r
					if err := read[second](&copy); err == nil {
						t.Error("second read succeeded")
					}
					return Text("must not commit")
				})
				req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ok"}`))
				req.Header.Set("Content-Type", "application/json")
				assertRequestResponse(t, app, req, 500)
			})
		}
	}
}

type gatedBody struct {
	*testBody
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (r *gatedBody) Read(buf []byte) (int, error) {
	r.once.Do(func() { close(r.started) })
	<-r.release
	return r.testBody.Read(buf)
}

func TestRequestConcurrentConsumption(t *testing.T) {
	for _, tt := range []struct {
		end  error
		want int
	}{{nil, 500}, {io.ErrUnexpectedEOF, 400}} {
		t.Run(http.StatusText(tt.want), func(t *testing.T) {
			source := &gatedBody{
				testBody: &testBody{Reader: strings.NewReader("data"), end: tt.end},
				started:  make(chan struct{}), release: make(chan struct{}),
			}
			app := New()
			app.Post("/", func(r *Request) Response {
				copy := *r
				done := make(chan error, 1)
				go func() { done <- readBodyError(&copy) }()
				<-source.started
				retry := make(chan error, 1)
				go func() { retry <- readJSONError(r) }()
				blocked := false
				select {
				case err := <-retry:
					if err != inputError(500) {
						t.Errorf("overlapping read: %v", err)
					}
				case <-time.After(2 * time.Second):
					t.Error("retry blocked on first read")
					blocked = true
				}
				close(source.release)
				if blocked {
					<-retry
				}
				err := <-done
				if (err == nil) != (tt.end == nil) {
					t.Errorf("first read returned %v", err)
				}
				if tt.end != nil && readBodyError(r) != err {
					t.Error("overlapping retry hid first read failure")
				}
				return Text("must not commit")
			})
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.Body = io.NopCloser(source)
			assertRequestResponse(t, app, req, tt.want)
			if source.bytes != 4 {
				t.Errorf("consumed %d bytes", source.bytes)
			}
		})
	}
}

func TestRequestReadStateIsolation(t *testing.T) {
	app := New()
	app.Post("/", func(r *Request) Response {
		if err := readJSONError(r); err != nil {
			return Failure(err)
		}
		return Text("ok")
	})
	var requests sync.WaitGroup
	for _, input := range []string{`{}`, `?`, `{}`, `?`, `{}`} {
		requests.Go(func() {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(input))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			want := http.StatusOK
			if input == "?" {
				want = http.StatusBadRequest
			}
			if rec.Code != want {
				t.Errorf("input %q: status=%d, want %d", input, rec.Code, want)
			}
		})
	}
	requests.Wait()
}

func TestRequestFailurePrecedence(t *testing.T) {
	for _, afterFailure := range []string{"panic", "abort", "cancel", "cancel reading", "replace response"} {
		t.Run(afterFailure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			app := New()
			app.Post("/", func(r *Request) Response {
				if afterFailure == "cancel reading" {
					cancel()
					if body, err := r.ReadBody(); body != nil || err != context.Canceled {
						t.Errorf("canceled read returned body=%q err=%v", body, err)
					}
					return Text("must not commit")
				}
				if err := readJSONError(r); err == nil {
					t.Error("invalid input succeeded")
				}
				switch afterFailure {
				case "panic":
					panic("private panic")
				case "abort":
					panic(http.ErrAbortHandler)
				case "cancel":
					cancel()
				}
				return Failure(errors.New("private replacement"))
			})
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("?")).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			switch afterFailure {
			case "panic":
				assertRequestResponse(t, app, req, 500)
			case "replace response":
				assertRequestResponse(t, app, req, 400)
			default:
				w := &trackingWriter{header: make(http.Header)}
				defer assertAborted(t, w)
				app.ServeHTTP(w, req)
			}
		})
	}
	for _, err := range []error{nil, errors.New("internal path /secret"), os.ErrDeadlineExceeded} {
		app := New()
		app.Get("/", func(*Request) Response { return Failure(err) })
		assertRequestResponse(t, app, httptest.NewRequest(http.MethodGet, "/", nil), 500)
	}
}

func TestRequestChunkedAndRawHandlerOnWire(t *testing.T) {
	app := New()
	app.Post("/managed", func(r *Request) Response {
		_, _ = r.ReadBody()
		return Text("managed")
	})
	app.HandleHTTP(http.MethodPost, "/raw", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n, err := io.Copy(io.Discard, r.Body); err != nil || n != (1<<20)+1 || len(r.TransferEncoding) != 1 {
			t.Errorf("standard handler: n=%d err=%v transfer=%v", n, err, r.TransferEncoding)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	app.Get("/head", func(*Request) Response { return Failure(nil) })
	server := httptest.NewServer(app)
	defer server.Close()
	for _, tt := range []struct {
		path string
		size int
		want int
	}{{"/managed", 8, 200}, {"/managed", (1 << 20) + 1, 413}, {"/raw", (1 << 20) + 1, 202}} {
		body := io.LimitReader(strings.NewReader(strings.Repeat("x", tt.size)), int64(tt.size))
		resp, err := server.Client().Post(server.URL+tt.path, "text/plain", body)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != tt.want {
			t.Errorf("%s: status=%d err=%v; want %d", tt.path, resp.StatusCode, err, tt.want)
		}
	}
	conn := dialTestServer(t, server.Listener.Addr().String())
	defer conn.Close()
	if _, err := io.WriteString(conn, "HEAD /head HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodHead})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	remaining, err := io.ReadAll(reader)
	if resp.StatusCode != 500 || len(remaining) != 0 || err != nil {
		t.Errorf("HEAD failure: status=%d wire body=%q err=%v", resp.StatusCode, remaining, err)
	}
}

func TestRequestReadInterruptedOnWire(t *testing.T) {
	for _, reason := range []string{"read timeout", "premature peer EOF"} {
		t.Run(reason, func(t *testing.T) {
			app := New()
			result := make(chan error, 1)
			app.Post("/", func(r *Request) Response {
				body, err := r.ReadBody()
				if body != nil {
					t.Errorf("partial read: body=%q err=%v", body, err)
				}
				result <- err
				return Text("must not commit")
			})
			server := httptest.NewUnstartedServer(app)
			if reason == "read timeout" {
				server.Config.ReadTimeout = 400 * time.Millisecond
			}
			server.Start()
			defer server.Close()
			conn := dialTestServer(t, server.Listener.Addr().String())
			defer conn.Close()
			if _, err := io.WriteString(conn, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 5\r\n\r\nx"); err != nil {
				t.Fatal(err)
			}
			if reason == "premature peer EOF" {
				if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
					t.Fatal(err)
				}
			}
			// net/http cancels this request on either network read failure. The
			// canceled context takes precedence over a classified HTTP response.
			if body, err := io.ReadAll(conn); err != nil || len(body) != 0 {
				t.Fatalf("interrupted request received %q, err=%v", body, err)
			}
			select {
			case err := <-result:
				if err != context.Canceled {
					t.Errorf("interrupted read returned %v", err)
				}
			default:
				t.Error("request did not reach managed handler")
			}
		})
	}
}
