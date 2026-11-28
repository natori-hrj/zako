package zako

import (
	"encoding/base64"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ReadJSON decodes a single non-null JSON value from an application/json body.
// It shares ReadBody's size limit and single attempt. On failure it returns the
// zero value of T and records the failure on the request.
func ReadJSON[T any](r *Request) (T, error) {
	var value, zero T
	err := r.consume(func() error {
		if !validJSONMediaType(r.request.Header.Values("Content-Type")) {
			return inputError(http.StatusUnsupportedMediaType)
		}
		body, err := r.readBody()
		if err != nil {
			return err
		}

		// Check the entire document even when T supplies a custom decoder.
		raw := jsontext.Value(body)
		if raw.Kind() == jsontext.KindNull || !raw.IsValid() {
			return inputError(http.StatusBadRequest)
		}
		err = json.Unmarshal(body, &value, json.RejectUnknownMembers(true), json.MatchCaseInsensitiveNames(false))
		if err != nil {
			return classifyJSONError(err)
		}
		return nil
	})
	if err != nil {
		return zero, err
	}
	return value, nil
}

func validJSONMediaType(values []string) bool {
	if len(values) != 1 {
		return false
	}
	value := values[0]
	if strings.ContainsFunc(value, func(c rune) bool { return c != '\t' && (c < ' ' || c > '~') }) {
		return false
	}
	_, parameter, hasParameter := strings.Cut(value, ";")
	if hasParameter {
		// mime.ParseMediaType accepts repeated identical parameters and extended
		// parameter names. Only one ordinary charset parameter is supported.
		name, _, assignment := strings.Cut(parameter, "=")
		if !assignment || strings.Contains(parameter, ";") || !strings.EqualFold(strings.Trim(name, " \t"), "charset") {
			return false
		}
	}
	media, params, err := mime.ParseMediaType(value)
	return err == nil && media == "application/json" &&
		(!hasParameter || strings.EqualFold(params["charset"], "utf-8"))
}

func classifyJSONError(err error) inputError {
	var syntax *jsontext.SyntacticError
	var base64Input base64.CorruptInputError
	var timeInput *time.ParseError
	if errors.As(err, &syntax) || errors.Is(err, json.ErrUnknownName) ||
		errors.Is(err, strconv.ErrRange) || errors.Is(err, strconv.ErrSyntax) ||
		errors.As(err, &base64Input) || errors.As(err, &timeInput) {
		return inputError(http.StatusBadRequest)
	}
	if semantic, ok := errors.AsType[*json.SemanticError](err); ok &&
		semantic != nil && semantic.Err == nil && semantic.GoType != nil && semantic.JSONKind != jsontext.KindInvalid {
		// Custom decoders can emit the same exported fields as a type mismatch.
		return inputError(http.StatusBadRequest)
	}
	return inputError(http.StatusInternalServerError)
}
