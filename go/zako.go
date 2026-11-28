package zako

import (
	"net/http"
	"strings"
)

type Zako struct {
	mux *http.ServeMux
}

func New() *Zako {
	return &Zako{
		mux: http.NewServeMux(),
	}
}

func (z *Zako) Get(path string, handler Handler) {
	if !strings.HasPrefix(path, "/") {
		panic("zako: route pattern must start with /")
	}
	if handler == nil {
		panic("zako: nil handler")
	}
	z.mux.HandleFunc("GET "+path, handler.serveHTTP)
}

func (z *Zako) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	z.mux.ServeHTTP(w, r)
}
