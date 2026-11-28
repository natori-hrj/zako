package zako

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

const maxBodyBytes = 1 << 20

// Request is the HTTP request seen by a managed Handler. Use it only during the
// handler call, and wait for any concurrent reads before returning.
type Request struct {
	request *http.Request
	body    *bodyState
}

// Context returns the original HTTP request context.
func (r *Request) Context() context.Context { return r.request.Context() }

// Method returns the request's HTTP method.
func (r *Request) Method() string { return r.request.Method }

// PathValue returns the value of a named ServeMux wildcard.
func (r *Request) PathValue(name string) string { return r.request.PathValue(name) }

// Query parses the URL query into fresh values. On error, no partial values are
// returned; use Failure(err) to send a bad request response.
func (r *Request) Query() (url.Values, error) {
	values, err := url.ParseQuery(r.request.URL.RawQuery)
	if err != nil {
		return nil, inputError(http.StatusBadRequest)
	}
	return values, nil
}

// HeaderValues returns a copy of the named header's values, or nil if absent.
func (r *Request) HeaderValues(name string) []string {
	return slices.Clone(r.request.Header.Values(name))
}

// ReadBody reads up to 1 MiB of request data and shares its single attempt with
// ReadJSON. On error, it returns no data and records the failure on the request.
func (r *Request) ReadBody() ([]byte, error) {
	var body []byte
	err := r.consume(func() error {
		var err error
		body, err = r.readBody()
		return err
	})
	if err != nil {
		return nil, err
	}
	return body, nil
}

// bodyState is shared by value copies of Request. Only the first caller may
// execute the operation; we never hold the mutex across I/O or custom decoding.
type bodyState struct {
	mu      sync.Mutex
	started bool
	failure error
}

func (r *Request) consume(read func() error) error {
	state := r.body
	state.mu.Lock()
	if state.started {
		if state.failure == nil {
			state.failure = inputError(http.StatusInternalServerError)
		}
		err := state.failure
		state.mu.Unlock()
		return err
	}
	state.started = true
	state.mu.Unlock()

	// A panic caught by the application still leaves the attempt failed.
	recorded := error(inputError(http.StatusInternalServerError))
	defer func() {
		state.mu.Lock()
		defer state.mu.Unlock()
		if recorded != nil {
			// The first attempt's own error takes priority over an overlapping retry.
			state.failure = recorded
		}
	}()
	ctx := r.Context()
	if canceled := ctx.Err(); canceled != nil {
		recorded = canceled
		return recorded
	}
	recorded = read()
	if canceled := ctx.Err(); canceled != nil {
		recorded = canceled
	}
	return recorded
}

func (s *bodyState) err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failure
}

func (r *Request) readBody() ([]byte, error) {
	encoding := r.request.Header.Values("Content-Encoding")
	if len(encoding) > 1 || (len(encoding) == 1 && !strings.EqualFold(strings.Trim(encoding[0], " \t"), "identity")) {
		return nil, inputError(http.StatusUnsupportedMediaType)
	}
	var body []byte
	var err error
	if r.request.Body != nil {
		body, err = io.ReadAll(io.LimitReader(r.request.Body, maxBodyBytes+1))
	}
	if len(body) > maxBodyBytes {
		return nil, inputError(http.StatusRequestEntityTooLarge)
	}
	if err == nil && int64(len(body)) >= r.request.ContentLength {
		return body, nil
	}
	if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, inputError(http.StatusBadRequest)
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return nil, inputError(http.StatusRequestTimeout)
	}
	return nil, inputError(http.StatusInternalServerError)
}
