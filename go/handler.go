package zako

import (
	"io"
	"net/http"
)

// Handler handles a request and returns the response that Zako will send.
type Handler func(*Request) Response

func (h Handler) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
	response := h.prepareResponse(r)

	header := w.Header()
	for name, value := range response.headers {
		header.Set(name, value)
	}
	if response.contentType == "" {
		header.Del("Content-Type")
	} else {
		header.Set("Content-Type", response.contentType)
	}
	header.Set("X-Content-Type-Options", "nosniff")
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
	w.WriteHeader(response.status)
	// After committing the status, a write failure cannot be replaced with an error response.
	if response.contentType != "" {
		_, _ = io.WriteString(w, response.body)
	}
}

func (h Handler) prepareResponse(r *http.Request) (prepared preparedResponse) {
	// Keep the fallback unless both the handler and validation complete.
	prepared = prepareFailure(http.StatusInternalServerError)
	defer func() {
		if recover() == http.ErrAbortHandler {
			panic(http.ErrAbortHandler)
		}
	}()

	state := &bodyState{}
	response := h(&Request{request: r, body: state})
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
	if failure := state.err(); failure != nil {
		response = Failure(failure)
	}
	return response.prepare()
}
