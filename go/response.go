package zako

import (
	json "encoding/json/v2"
	"errors"
	"maps"
	"net/http"
	"unicode/utf8"
)

const (
	maxResponseBytes = 1 << 20
	plainText        = "text/plain; charset=utf-8"
)

type responseKind uint8

const (
	responseInvalid responseKind = iota
	responseText
	responseJSON
	responseEmpty
	responseFailure
)

// Response is a response prepared for a managed Handler. Its zero value is invalid.
type Response struct {
	kind    responseKind
	status  int
	text    string
	details *responseDetails
}

// Details are immutable and copied on modification. Keeping them behind a
// pointer also keeps Response comparable.
type responseDetails struct {
	headers map[string]string
	marshal func() ([]byte, error)
}

// Text returns a plain-text response. Invalid UTF-8 or text larger than 1 MiB
// produces a generic HTTP 500 when the response is sent.
func Text(body string) Response {
	return Response{kind: responseText, status: http.StatusOK, text: body}
}

// JSON returns a response to be serialized before commitment. Nil values can
// encode as null. Referenced data must remain safe to read until serialization
// finishes, and while any reused response is being serialized.
func JSON[T any](value T) Response {
	return Response{
		kind:   responseJSON,
		status: http.StatusOK,
		details: &responseDetails{
			marshal: func() ([]byte, error) { return json.Marshal(value) },
		},
	}
}

// Empty returns a response without a body or a Content-Type.
func Empty(status int) Response {
	return (Response{kind: responseEmpty}).WithStatus(status)
}

type inputError int

func (e inputError) Error() string { return http.StatusText(int(e)) }

// Failure returns a generic response for a recognized Zako input error.
// Other errors, including nil, produce a generic HTTP 500.
func Failure(err error) Response {
	failure, ok := errors.AsType[inputError](err)
	if !ok || failure < http.StatusBadRequest || failure > 599 {
		failure = inputError(http.StatusInternalServerError)
	}
	return Response{kind: responseFailure, status: int(failure)}
}

// WithStatus derives a response with the given final status (200–599).
// Invalid changes invalidate the result. A Failure's status cannot be changed.
func (r Response) WithStatus(status int) Response {
	if r.kind == responseInvalid || status < 200 || status > 599 ||
		(r.kind == responseFailure && status != r.status) {
		return Response{}
	}
	switch status {
	case http.StatusNoContent, http.StatusResetContent, http.StatusNotModified:
		if r.kind != responseEmpty {
			return Response{}
		}
	}
	r.status = status
	return r
}

// WithHeader derives a response with one value for the named field. Invalid
// fields and attempts to set protected fields invalidate the result.
func (r Response) WithHeader(name, value string) Response {
	if r.kind == responseInvalid || !validHTTPToken(name) || !validHeaderValue(value) {
		return Response{}
	}
	name = http.CanonicalHeaderKey(name)
	switch name {
	case "Content-Type", "Content-Encoding", "X-Content-Type-Options", "Date",
		"Content-Length", "Transfer-Encoding", "Connection", "Trailer",
		"Upgrade", "Keep-Alive", "Proxy-Connection", "Te", "Http2-Settings":
		return Response{}
	}
	details := responseDetails{}
	if r.details != nil {
		details = *r.details
	}
	details.headers = maps.Clone(details.headers)
	if details.headers == nil {
		details.headers = make(map[string]string)
	}
	details.headers[name] = value
	r.details = &details
	return r
}

func validHeaderValue(value string) bool {
	for i := range len(value) {
		c := value[i]
		if (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

type preparedResponse struct {
	status      int
	contentType string
	body        string
	headers     map[string]string
}

func prepareFailure(status int) preparedResponse {
	return preparedResponse{status: status, contentType: plainText, body: http.StatusText(status) + "\n"}
}

func (r Response) prepare() preparedResponse {
	out := preparedResponse{status: r.status}
	switch r.kind {
	case responseText:
		if len(r.text) > maxResponseBytes || !utf8.ValidString(r.text) {
			return prepareFailure(http.StatusInternalServerError)
		}
		out.contentType, out.body = plainText, r.text
	case responseJSON:
		encoded, err := r.details.marshal()
		if err != nil || len(encoded) > maxResponseBytes {
			return prepareFailure(http.StatusInternalServerError)
		}
		out.contentType, out.body = "application/json", string(encoded)
	case responseFailure:
		out = prepareFailure(r.status)
	case responseEmpty:
	default:
		return prepareFailure(http.StatusInternalServerError)
	}
	if r.details != nil {
		out.headers = r.details.headers
	}
	return out
}
