package zako

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type panickingDecode struct{}

func (*panickingDecode) UnmarshalJSON([]byte) error {
	panic("internal decoder failure")
}

func TestRecoveredDecoderPanicKeepsRequestFailed(t *testing.T) {
	app := New()
	app.Post("/", func(r *Request) Response {
		func() {
			defer func() {
				if got := recover(); got != "internal decoder failure" {
					t.Errorf("unexpected decoder panic: %v", got)
				}
			}()
			_, _ = ReadJSON[panickingDecode](r)
		}()
		return Text("normal response").WithHeader("X-Example", "normal")
	})
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	w := &trackingWriter{header: make(http.Header)}
	app.ServeHTTP(w, req)
	if len(w.statuses) != 1 || w.statuses[0] != 500 || w.writes != 1 ||
		w.body.String() != "Internal Server Error\n" || w.committedHeader.Get("X-Example") != "" {
		t.Fatalf("recovered decoder panic did not preserve a generic failure: status=%v body=%q headers=%v",
			w.statuses, w.body.String(), w.committedHeader)
	}
}
