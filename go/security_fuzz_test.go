package zako

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func FuzzAuthorityCanonicalKey(f *testing.F) {
	for _, seed := range []string{"", "localhost:3000", "Example.COM.:443", "example.org",
		"127.0.0.1:80", "[2001:db8::1]:443", "[::1]", "example.org:0443", "例.example"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		key, ok := authorityKey(input)
		if !ok {
			return
		}
		canonical, valid := authorityKey(key)
		if !valid || canonical != key {
			t.Fatal("accepted authority does not have a stable canonical key")
		}
		if key != input && (strings.HasPrefix(input, "[") || key != strings.ToLower(input)) {
			t.Fatal("accepted authority changed more than DNS letter case")
		}
		for i := range len(key) {
			if key[i] <= ' ' || key[i] >= 0x7f {
				t.Fatal("accepted authority contains a non-printable or non-ASCII byte")
			}
		}
	})
}

func FuzzManagedResponseHeader(f *testing.F) {
	f.Add("X-Example", "ordinary value")
	f.Add("X-Example", "value\twith tab")
	f.Add("Content-Type", "application/json")
	f.Add("cOnTeNt-LeNgTh", "7")
	f.Add("X Example", "value")
	f.Add("X-Example", "\x00")
	f.Add("", "")
	f.Fuzz(func(t *testing.T, name, value string) {
		const payload = "example"
		app := New()
		app.Get("/", func(*Request) Response { return Text(payload).WithHeader(name, value) })
		w := &trackingWriter{header: make(http.Header)}
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if len(w.statuses) != 1 || w.writes != 1 {
			t.Fatal("managed response did not commit exactly once")
		}
		if w.committedHeader.Get("Content-Type") != "text/plain; charset=utf-8" ||
			w.committedHeader.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal("managed response lost a protected header")
		}
		switch w.statuses[0] {
		case http.StatusOK:
			if w.body.String() != payload || len(w.committedHeader) != 3 ||
				w.committedHeader.Get(name) != value {
				t.Fatal("accepted response did not preserve the header and body")
			}
			if strings.ContainsAny(value, "\x00\r\n") {
				t.Fatal("accepted header contains a forbidden byte")
			}
		case http.StatusInternalServerError:
			if w.body.String() != "Internal Server Error\n" || len(w.committedHeader) != 2 {
				t.Fatal("failed response retained rejected headers or body")
			}
		default:
			t.Fatal("unexpected managed status")
		}
	})
}

func FuzzStrictJSONFailureState(f *testing.F) {
	for _, seed := range []string{"", `{"name":"zako"}`, `{}`, `null`, `{"name":12}`,
		`{"name":"first","name":"second"}`, `{"name":"zako","extra":true}`, `{"name":`} {
		f.Add(seed)
	}
	type message struct {
		Name string `json:"name"`
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			t.Skip("body size boundaries are covered by deterministic tests")
		}
		want := http.StatusOK
		app := New()
		app.Post("/", func(r *Request) Response {
			value, err := ReadJSON[message](r)
			if err != nil {
				want = http.StatusBadRequest
				if value != (message{}) {
					t.Fatal("failed decode returned a partial value")
				}
			}
			return Text("decoded")
		})
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(input))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("got %d; expected %d for a plain string DTO", rec.Code, want)
		}
		if want == http.StatusBadRequest && rec.Body.String() != "Bad Request\n" {
			t.Fatal("decode failure sent a non-generic body")
		}
	})
}
