package zako

import (
	"errors"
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

// Response is a response prepared for a managed Handler. Its zero value is invalid.
type Response struct {
	body    string
	isText  bool
	failure inputError
}

// Text returns a plain-text response. Invalid UTF-8 or text larger than 1 MiB
// produces a generic HTTP 500 when the response is sent.
func Text(body string) Response { return Response{body: body, isText: true} }

type inputError int

func (e inputError) Error() string { return http.StatusText(int(e)) }

// Failure returns a generic response for a recognized Zako input error.
// Other errors, including nil, produce a generic HTTP 500.
func Failure(err error) Response {
	if failure, ok := errors.AsType[inputError](err); ok {
		return Response{failure: failure}
	}
	return Response{failure: inputError(http.StatusInternalServerError)}
}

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

	state := &bodyState{}
	response := h(&Request{request: r, body: state})
	if failure := state.err(); failure != nil {
		response = Failure(failure)
	}
	if response.failure != 0 {
		return int(response.failure), response.failure.Error() + "\n"
	}
	if !response.isText || len(response.body) > maxTextBytes || !utf8.ValidString(response.body) {
		return status, body
	}
	return http.StatusOK, response.body
}
