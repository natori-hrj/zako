package zako

import (
	"net/http"
	"strings"
)

// Zako is an HTTP application. Create it with New; its zero value is not usable.
type Zako struct {
	mux *http.ServeMux
}

// New creates an HTTP application with no routes.
func New() *Zako {
	return &Zako{
		mux: http.NewServeMux(),
	}
}

// Get registers a managed handler for GET. GET patterns also match HEAD.
func (z *Zako) Get(pattern string, h Handler) {
	z.Handle(http.MethodGet, pattern, h)
}

// Post registers a managed handler for POST.
func (z *Zako) Post(pattern string, h Handler) {
	z.Handle(http.MethodPost, pattern, h)
}

// Put registers a managed handler for PUT.
func (z *Zako) Put(pattern string, h Handler) {
	z.Handle(http.MethodPut, pattern, h)
}

// Patch registers a managed handler for PATCH.
func (z *Zako) Patch(pattern string, h Handler) {
	z.Handle(http.MethodPatch, pattern, h)
}

// Delete registers a managed handler for DELETE.
func (z *Zako) Delete(pattern string, h Handler) {
	z.Handle(http.MethodDelete, pattern, h)
}

// Handle registers a managed handler using an exact method and a path pattern.
// Invalid or conflicting registrations panic.
func (z *Zako) Handle(method, pathPattern string, h Handler) {
	if h == nil {
		panic("zako: nil handler")
	}
	z.register(method, pathPattern, http.HandlerFunc(h.serveHTTP))
}

// HandleHTTP registers a standard HTTP handler without managed response protections.
// ServeMux rejects nil interfaces and nil http.HandlerFunc values. Other typed nil
// handlers must be safe to call with their nil receiver.
func (z *Zako) HandleHTTP(method, pathPattern string, h http.Handler) {
	z.register(method, pathPattern, h)
}

func (z *Zako) register(method, pathPattern string, h http.Handler) {
	if !validHTTPToken(method) {
		panic("zako: invalid HTTP method")
	}
	if !strings.HasPrefix(pathPattern, "/") {
		panic("zako: route pattern must start with /")
	}
	z.mux.Handle(method+" "+pathPattern, h)
}

func validHTTPToken(token string) bool {
	if token == "" {
		return false
	}
	for _, char := range token {
		switch {
		case 'A' <= char && char <= 'Z', 'a' <= char && char <= 'z', '0' <= char && char <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", char):
		default:
			return false
		}
	}
	return true
}

// ServeHTTP dispatches the request to a registered route. Use Run or RunContext
// to serve with managed server settings and Host validation.
func (z *Zako) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	z.mux.ServeHTTP(w, r)
}
