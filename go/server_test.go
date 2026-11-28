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
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestServerConfiguration(t *testing.T) {
	server, network, err := New().newServer(nil)
	if err != nil || network != "tcp4" {
		t.Fatalf("default configuration: network=%q, err=%v", network, err)
	}

	if got, want := server.Addr, "127.0.0.1:3000"; got != want {
		t.Errorf("Addr = %q, want %q", got, want)
	}
	if got, want := server.ReadHeaderTimeout, 5*time.Second; got != want {
		t.Errorf("ReadHeaderTimeout = %v, want %v", got, want)
	}
	if got, want := server.ReadTimeout, 10*time.Second; got != want {
		t.Errorf("ReadTimeout = %v, want %v", got, want)
	}
	if got, want := server.WriteTimeout, 10*time.Second; got != want {
		t.Errorf("WriteTimeout = %v, want %v", got, want)
	}
	if got, want := server.IdleTimeout, 60*time.Second; got != want {
		t.Errorf("IdleTimeout = %v, want %v", got, want)
	}
	if got, want := server.MaxHeaderBytes, 1<<20; got != want {
		t.Errorf("MaxHeaderBytes = %d, want %d", got, want)
	}
	if !server.DisableGeneralOptionsHandler {
		t.Error("net/http must pass OPTIONS * to the Host filter")
	}
}

func TestServerOptions(t *testing.T) {
	app := New()
	for _, tt := range []struct {
		addr, network string
		hosts         []string
	}{
		{"0.0.0.0:8080", "tcp4", []string{"Example.COM:8080", "example.net"}},
		{"[::]:8080", "tcp6", []string{"[2001:db8::1]", "[2001:db8::1]:8080"}},
		{"127.0.0.1:8080", "tcp4", []string{"example.com."}},
	} {
		server, network, err := app.newServer([]ServerOption{ListenExternalHTTP(tt.addr, tt.hosts...)})
		if err != nil || network != tt.network || server.Addr != tt.addr {
			t.Fatalf("valid %q: network=%q, err=%v", tt.addr, network, err)
		}
	}
	for _, address := range []string{
		"localhost:80", ":80", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:65536",
		"127.0.0.1:+80", "127.0.0.1:080", "127.0.0.1:http", "999.0.0.1:80",
		"::1:80", "[fe80::1%eth0]:80", "[::ffff:127.0.0.1]:80", "[127.0.0.1]:80",
	} {
		if _, _, err := app.newServer([]ServerOption{ListenExternalHTTP(address, "example.com")}); err == nil {
			t.Errorf("accepted invalid listener address %q", address)
		}
	}
	for _, authority := range []string{
		"", "*.example.com", "example.com,other.com", "example.com:80:90", "example.com:",
		"example.com:0", "example.com:65536", "example.com:080", "example.com: 80",
		"example.com\r\n", "example.com/path", "example.com\\path", "user@example.com",
		"foo..example.com", "-foo.com", "foo-.com", "föö.example", "foo_bar.example",
		"127.000.0.1", "2001:db8::1", "[::1", "[::1]x", "[::1]:", "[example.com]",
		"[fe80::1%eth0]", "[::ffff:127.0.0.1]",
	} {
		if _, _, err := app.newServer([]ServerOption{ListenExternalHTTP("0.0.0.0:8080", authority)}); err == nil {
			t.Errorf("accepted invalid authority %q", authority)
		}
	}
	valid := ListenExternalHTTP("0.0.0.0:8080", "example.com")
	for _, options := range [][]ServerOption{
		{{}}, {valid, valid}, {ListenExternalHTTP("0.0.0.0:8080")},
	} {
		if _, _, err := app.newServer(options); err == nil {
			t.Errorf("accepted invalid options: %v", options)
		}
	}
}

func TestAuthorityMatching(t *testing.T) {
	app := New()
	server, _, err := app.newServer([]ServerOption{
		ListenExternalHTTP("127.0.0.1:1234", "K.example:1234", "named.example", "[2001:db8::1]:1234"),
	})
	if err != nil {
		t.Fatal(err)
	}
	app.Get("/", func(*Request) Response { return Text("ok") })
	for _, tt := range []struct {
		host string
		want int
	}{
		{"k.EXAMPLE:1234", 200}, {"named.example", 200}, {"[2001:db8::1]:1234", 200},
		{"K.example:1234", 400}, {"k.example", 400}, {"k.example.:1234", 400},
		{"k.example:1235", 400}, {"named.example:80", 400}, {"[2001:DB8::1]:1234", 400},
		{"[2001:0db8::1]:1234", 400}, {"", 400},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Host = tt.host
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, r)
		if w.Code != tt.want {
			t.Errorf("Host %q: got %d, want %d", tt.host, w.Code, tt.want)
		}
	}
}

func TestStartupErrors(t *testing.T) {
	app := New()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := app.RunContext(ctx); err != context.Canceled {
		t.Fatalf("pre-canceled RunContext returned %v", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addr := l.Addr().String()
	if err := app.RunContext(ctx, ListenExternalHTTP(addr, "example.com")); err != context.Canceled {
		t.Fatalf("pre-canceled context must take precedence over occupied bind: %v", err)
	}
	err = app.RunContext(t.Context(), ListenExternalHTTP(addr, "example.com"))
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "listen" {
		t.Fatalf("occupied address did not return bind error: %v", err)
	}
	if err := app.RunContext(t.Context(), ListenExternalHTTP(addr, "*")); err == nil || errors.As(err, &op) {
		t.Fatalf("want configuration error before bind, got %v", err)
	}
}

func TestServerHostOnWire(t *testing.T) {
	app := New()
	var managed, standard atomic.Int32
	app.Get("/managed", func(*Request) Response {
		managed.Add(1)
		return Text("managed")
	})
	app.HandleHTTP(http.MethodGet, "/standard", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		standard.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusAccepted)
	}))
	server, network, err := app.newServer(nil)
	if err != nil {
		t.Fatal(err)
	}
	addr, cancel, done := startTestServer(t, server, network, time.Second)
	for _, tt := range []struct {
		name, method, target, host, extra string
		status                            int
	}{
		{"canonical", "GET", "/managed", "127.0.0.1:3000", "", 200},
		{"alias and case", "GET", "/standard", "LoCalHost:3000", "", 202},
		{"port", "GET", "/managed", "localhost:3001", "", 400},
		{"missing port", "GET", "/standard", "localhost", "", 400},
		{"forwarding headers", "GET", "/standard", "other.example:3000",
			"Forwarded: host=localhost:3000\r\nX-Forwarded-Host: localhost:3000\r\nX-Forwarded-For: 127.0.0.1\r\nX-Forwarded-Proto: http\r\n", 400},
		{"absolute form rejected", "GET", "http://other.example:3000/managed", "localhost:3000", "", 400},
		{"absolute form accepted", "GET", "http://localhost:3000/managed", "other.example:3000", "", 200},
		{"asterisk rejected", "OPTIONS", "*", "other.example:3000", "", 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conn := dialTestServer(t, addr)
			defer conn.Close()
			_, err := fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n%s\r\n",
				tt.method, tt.target, tt.host, tt.extra)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: tt.method})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tt.status || (tt.status == 400 && string(body) != "Bad Request\n") {
				t.Fatalf("status=%d body=%q; want %d", resp.StatusCode, body, tt.status)
			}
			if tt.status == 200 && (string(body) != "managed" ||
				resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
				resp.Header.Get("X-Content-Type-Options") != "nosniff") {
				t.Errorf("managed response: %v %q", resp.Header, body)
			}
			if tt.status == 202 && (resp.Header.Get("Content-Type") != "application/octet-stream" ||
				resp.Header.Get("X-Content-Type-Options") != "") {
				t.Errorf("standard response: %v", resp.Header)
			}
		})
	}
	if managed.Load() != 2 || standard.Load() != 1 {
		t.Errorf("handler calls: managed=%d standard=%d; want 2, 1", managed.Load(), standard.Load())
	}
	// The same application can still be served by a caller-owned HTTP server.
	req := httptest.NewRequest(http.MethodGet, "http://other.example/managed", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("caller-owned server path: status=%d headers=%v", rec.Code, rec.Header())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestServerDrain(t *testing.T) {
	for _, tt := range []struct {
		name  string
		grace time.Duration
	}{
		{"normal", 3 * time.Second},
		{"expired", 100 * time.Millisecond},
	} {
		t.Run(tt.name, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			finished := make(chan struct{})
			released := false
			defer func() {
				if !released {
					close(release)
				}
			}()
			app := New()
			app.Get("/", func(r *Request) Response {
				defer close(finished)
				close(started)
				<-release
				if r.Context().Err() != nil {
					return Text("request canceled")
				}
				return Text("drained")
			})
			server, network, err := app.newServer(nil)
			if err != nil {
				t.Fatal(err)
			}
			closed := make(chan struct{})
			server.RegisterOnShutdown(func() { close(closed) })
			addr, cancel, done := startTestServer(t, server, network, tt.grace)
			conn := dialTestServer(t, addr)
			defer conn.Close()
			if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: localhost:3000\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("handler did not start")
			}
			cancel()
			select {
			case <-closed:
			case <-time.After(5 * time.Second):
				t.Fatal("shutdown did not start")
			}
			if probe, err := net.DialTimeout("tcp4", addr, time.Second); err == nil {
				probe.Close()
				t.Fatal("listener still accepting after shutdown")
			}
			if tt.name == "normal" {
				close(release)
				released = true
				resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || resp.StatusCode != 200 || string(body) != "drained" {
					t.Fatalf("drain response: status=%d body=%q err=%v", resp.StatusCode, body, err)
				}
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			} else {
				if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("want drain deadline, got %v", err)
				}
				if _, err := bufio.NewReader(conn).ReadByte(); err != io.EOF {
					t.Fatalf("want closed connection, got %v", err)
				}
				close(release)
				released = true
			}
			<-finished
		})
	}
}

func TestServePropagatesListenerFailure(t *testing.T) {
	server, network, err := New().newServer(nil)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen(network, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	if err := serveContext(t.Context(), server, listener, time.Second); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("want listener error, got %v", err)
	}
}

func TestManagedServerHeaderLimits(t *testing.T) {
	t.Run("incomplete header", func(t *testing.T) {
		server, network, err := New().newServer(nil)
		if err != nil {
			t.Fatal(err)
		}
		// Exercise the standard timer without a five-second wait or a sleep.
		server.ReadHeaderTimeout = 100 * time.Millisecond
		addr, _, _ := startTestServer(t, server, network, time.Second)
		conn := dialTestServer(t, addr)
		defer conn.Close()
		if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: "); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(conn); err != nil {
			t.Fatalf("server did not terminate incomplete request: %v", err)
		}
	})
	t.Run("oversize header", func(t *testing.T) {
		server, network, err := New().newServer(nil)
		if err != nil {
			t.Fatal(err)
		}
		addr, _, _ := startTestServer(t, server, network, time.Second)
		conn := dialTestServer(t, addr)
		defer conn.Close()
		if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: localhost:3000\r\nX-Large: "+
			strings.Repeat("x", server.MaxHeaderBytes+8192)+"\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
			t.Fatalf("status=%d; want 431", resp.StatusCode)
		}
	})
}

func startTestServer(t *testing.T, server *http.Server, network string, grace time.Duration) (string, context.CancelFunc, <-chan error) {
	t.Helper()
	listener, err := net.Listen(network, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- serveContext(ctx, server, listener, grace)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("test server shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			server.Close()
			t.Error("test server did not stop")
		}
	})
	return listener.Addr().String(), cancel, done
}

func dialTestServer(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	return conn
}
