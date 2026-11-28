package zako

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestRouting(t *testing.T) {
	app := New()

	app.Get("/hello", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello, zako!")
	})

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string
		wantAllow  []string
	}{
		{
			name:       "GET success",
			method:     http.MethodGet,
			path:       "/hello",
			wantStatus: http.StatusOK,
			wantBody:   "hello, zako!",
		},
		{
			name:       "Not found",
			method:     http.MethodGet,
			path:       "/unknown",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "Method not allowed",
			method:     http.MethodPost,
			path:       "/hello",
			wantStatus: http.StatusMethodNotAllowed,
			wantAllow:  []string{http.MethodGet, http.MethodHead},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			rec := httptest.NewRecorder()

			app.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}

			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}

			if tt.wantAllow != nil {
				allow := strings.Split(strings.Join(rec.Header().Values("Allow"), ","), ",")
				for i := range allow {
					allow[i] = strings.TrimSpace(allow[i])
				}
				slices.Sort(allow)
				if !slices.Equal(allow, tt.wantAllow) {
					t.Errorf("Allow methods = %q, want %q", allow, tt.wantAllow)
				}
			}
		})
	}

	t.Run("HEAD success", func(t *testing.T) {
		// Use a real HTTP response: a ResponseRecorder would retain the handler's writes for HEAD.
		server := httptest.NewServer(app)
		defer server.Close()

		resp, err := server.Client().Head(server.URL + "/hello")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) != 0 {
			t.Errorf("HEAD body = %q, want empty", body)
		}
	})
}
