package zako

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

type jsonInput struct {
	Name  string    `json:"name"`
	Count int8      `json:"count"`
	Bytes []byte    `json:"bytes"`
	Date  time.Time `json:"date"`
}

func TestRequestStrictJSON(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       int
	}{
		{"valid", ` {"name":"zako","count":4} `, 200},
		{"empty", "", 400},
		{"null", " \t\r\nnull ", 400},
		{"invalid UTF-8", "{\"name\":\"\xff\"}", 400},
		{"duplicate", `{"name":"a","name":"b"}`, 400},
		{"escaped duplicate", `{"name":"a","na\u006de":"b"}`, 400},
		{"unknown", `{"name":"partial","unknown":true}`, 400},
		{"wrong case", `{"name":"partial","Count":4}`, 400},
		{"type", `{"name":"partial","count":"4"}`, 400},
		{"root type", `[]`, 400},
		{"overflow", `{"name":"partial","count":128}`, 400},
		{"invalid integer syntax", `{"name":"partial","count":1.25}`, 400},
		{"invalid base64", `{"name":"partial","bytes":"?"}`, 400},
		{"invalid timestamp", `{"name":"partial","date":"yesterday"}`, 400},
		{"truncated", `{"name":"partial"`, 400},
		{"multiple documents", `{"name":"partial"} {}`, 400},
		{"trailing bytes", `{"name":"partial"} ?`, 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Post("/", func(r *Request) Response {
				got, err := ReadJSON[jsonInput](r)
				if tt.want == 200 {
					if !reflect.DeepEqual(got, jsonInput{Name: "zako", Count: 4}) || err != nil {
						t.Errorf("decoded %+v, err=%v", got, err)
					}
				} else if !reflect.DeepEqual(got, jsonInput{}) || err == nil {
					t.Errorf("decode failure returned %+v, err=%v", got, err)
				}
				return Text("ok")
			})
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			if tt.want == 200 {
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				if rec.Code != 200 || rec.Body.String() != "ok" {
					t.Errorf("status=%d body=%q", rec.Code, rec.Body)
				}
			} else {
				assertRequestResponse(t, app, req, tt.want)
			}
		})
	}
}

func TestRequestJSONMediaType(t *testing.T) {
	for _, tt := range []struct {
		name   string
		values []string
		valid  bool
	}{
		{"bare", []string{"application/json"}, true},
		{"quoted", []string{`Application/JSON; CHARSET="Utf-8"`}, true},
		{"absent", nil, false},
		{"empty", []string{""}, false},
		{"vendor type", []string{"application/example+json"}, false},
		{"wrong charset", []string{"application/json; charset=latin-1"}, false},
		{"empty charset", []string{`application/json; charset=""`}, false},
		{"missing value", []string{"application/json; charset"}, false},
		{"trailing delimiter", []string{"application/json;"}, false},
		{"duplicate charset", []string{"application/json; charset=utf-8; charset=utf-8"}, false},
		{"extended charset", []string{"application/json; charset*=utf-8''utf-8"}, false},
		{"other parameter", []string{"application/json; profile=example"}, false},
		{"comma separated", []string{"application/json, application/json"}, false},
		{"multiple headers", []string{"application/json", "application/json"}, false},
		{"non-ASCII whitespace", []string{"application/json\u00a0"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := New()
			app.Post("/", func(r *Request) Response {
				return Failure(readJSONError(r))
			})
			source := &testBody{Reader: strings.NewReader("{}")}
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.Header["Content-Type"] = tt.values
			req.Body = io.NopCloser(source)
			if tt.valid {
				app = New()
				app.Post("/", func(r *Request) Response {
					if err := readJSONError(r); err != nil {
						t.Errorf("valid media type: %v", err)
						return Failure(err)
					}
					return Text("ok")
				})
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				if rec.Code != 200 || source.bytes != 2 {
					t.Errorf("status=%d consumed=%d", rec.Code, source.bytes)
				}
			} else {
				assertRequestResponse(t, app, req, 415)
				if source.bytes != 0 {
					t.Errorf("rejected media type consumed %d bytes", source.bytes)
				}
			}
		})
	}
}

type failingJSON struct {
	Touched bool
}

func (d *failingJSON) UnmarshalJSON([]byte) error {
	d.Touched = true
	return errors.New("private decoder error /secret")
}

type lookalikeJSON jsonInput

func (*lookalikeJSON) UnmarshalJSON([]byte) error {
	return &json.SemanticError{
		ByteOffset: 8, JSONPointer: "/name", JSONKind: jsontext.KindNumber,
		GoType: reflect.TypeFor[string](),
	}
}

func TestRequestJSONErrorClassification(t *testing.T) {
	const input = `{"name":1}`
	var standard jsonInput
	var custom lookalikeJSON
	standardErr, ok := errors.AsType[*json.SemanticError](json.Unmarshal([]byte(input), &standard))
	customErr, customOK := errors.AsType[*json.SemanticError](json.Unmarshal([]byte(input), &custom))
	if !ok || !customOK ||
		standardErr.ByteOffset != customErr.ByteOffset || standardErr.JSONPointer != customErr.JSONPointer ||
		standardErr.JSONKind != customErr.JSONKind || !reflect.DeepEqual(standardErr.JSONValue, customErr.JSONValue) ||
		standardErr.GoType != customErr.GoType || standardErr.Err != nil || customErr.Err != nil {
		t.Fatalf("standard and custom mismatch information differ: %v, %v", standardErr, customErr)
	}

	app := New()
	app.Post("/custom", func(r *Request) Response {
		got, err := ReadJSON[failingJSON](r)
		if got.Touched || err == nil {
			t.Errorf("custom decoder failure returned %+v, err=%v", got, err)
		}
		return Failure(err)
	})
	app.Post("/lookalike", func(r *Request) Response {
		got, err := ReadJSON[lookalikeJSON](r)
		if !reflect.DeepEqual(got, lookalikeJSON{}) || err == nil {
			t.Errorf("semantic error returned %+v, err=%v", got, err)
		}
		return Failure(err)
	})
	app.Post("/unsupported", func(r *Request) Response {
		got, err := ReadJSON[struct {
			Name chan int `json:"name"`
		}](r)
		if got.Name != nil || err == nil {
			t.Errorf("unsupported DTO returned %+v, err=%v", got, err)
		}
		return Failure(err)
	})
	for _, tt := range []struct {
		path, body string
		status     int
	}{
		{"/lookalike", input, 400},
		{"/custom", input, 500},
		{"/custom", `{"name":1,"name":2}`, 400},
		{"/custom", `{"name":1} ?`, 400},
		{"/unsupported", input, 500},
	} {
		req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		assertRequestResponse(t, app, req, tt.status)
	}
}
