package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	zako "github.com/natori-hrj/zako/go"
)

func TestEcho(t *testing.T) {
	app := zako.New()
	app.Post("/echo", echo)

	for _, tc := range []struct {
		name, input, body string
		status            int
	}{
		{"message", `{"text":"stay weak"}`, `{"text":"stay weak"}`, http.StatusOK},
		{"unknown member", `{"text":"hi","extra":true}`, "Bad Request\n", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(tc.input))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Fatalf("got %d %q, want %d %q", rec.Code, rec.Body, tc.status, tc.body)
			}
		})
	}
}
