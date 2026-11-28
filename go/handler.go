package zako

import (
	"context"
	"io"
	"net/http"
	"unicode/utf8"
)

const (
	maxTextBytes      = 1 << 20
	internalErrorBody = "Internal Server Error\n"
)

// Handler handles a request and returns the response that Zako will send.
type Handler func(*Request) Response

// Request is the HTTP request seen by a managed Handler.
type Request struct {
	request *http.Request
}

// Context returns the original HTTP request context.
func (r *Request) Context() context.Context { return r.request.Context() }

// Method returns the request's HTTP method.
func (r *Request) Method() string { return r.request.Method }

// PathValue returns the value of a named ServeMux wildcard.
func (r *Request) PathValue(name string) string { return r.request.PathValue(name) }

// Response is a response prepared for a managed Handler. Its zero value is invalid.
type Response struct {
	body   string
	isText bool
}

// Text returns a plain-text response. Invalid UTF-8 or text larger than 1 MiB
// produces a generic HTTP 500 when the response is sent.
func Text(body string) Response { return Response{body: body, isText: true} }

func (h Handler) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
	status, body := h.prepareResponse(r)

	header := w.Header()
	header.Set("Content-Type", "text/plain; charset=utf-8")
	header.Set("X-Content-Type-Options", "nosniff")
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
	w.WriteHeader(status)
	// After committing the status, a write failure cannot be replaced with an error response.
	_, _ = io.WriteString(w, body)
}

func (h Handler) prepareResponse(r *http.Request) (status int, body string) {
	// Keep the fallback unless both the handler and validation complete.
	status, body = http.StatusInternalServerError, internalErrorBody
	defer func() {
		if recover() == http.ErrAbortHandler {
			panic(http.ErrAbortHandler)
		}
	}()

	response := h(&Request{request: r})
	if !response.isText || len(response.body) > maxTextBytes || !utf8.ValidString(response.body) {
		return status, body
	}
	return http.StatusOK, response.body
}
