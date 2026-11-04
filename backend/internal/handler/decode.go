package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-chi/chi/v5"
)

// StrictJSON makes a request body with a field the endpoint does not know an error. While it is false (the first release after this
// rule was added) such fields are only logged, field name and route, never values, so an old client or a phone's queued
// request is not broken: find who still sends them in the log, then turn it on (STRICT_JSON=true).
var StrictJSON = false

const defaultBodyLimit = 1 << 20 // 1 MB; the upload routes read their own bodies

var errTrailing = errors.New("unexpected data after the JSON value")

// readJSON decodes the request body into v and nothing else: the body is capped at max bytes, it must hold exactly one JSON value,
// and v is a typed struct, so a value of the wrong shape (for example {"email":{"$ne":""}} for a string) is an error, never a query.
func readJSON(r *http.Request, w http.ResponseWriter, v any, max int64) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	err = dec.Decode(v)
	if err != nil && strings.HasPrefix(err.Error(), "json: unknown field") {
		if StrictJSON {
			return err
		}
		// #nosec G706 -- the field name is already quoted by encoding/json (control characters are escaped); the route is our own pattern
		log.Printf("request has a field the endpoint does not know (%s) on %s %s", strings.TrimPrefix(err.Error(), "json: unknown field "), r.Method, routeOf(r))
		reflect.ValueOf(v).Elem().Set(reflect.Zero(reflect.TypeOf(v).Elem())) // the strict pass stopped half way
		dec = json.NewDecoder(bytes.NewReader(body))
		err = dec.Decode(v)
	}
	if err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errTrailing
	}
	return nil
}

func routeOf(r *http.Request) string {
	if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
		return rc.RoutePattern()
	}
	return "(unrouted)"
}

// decodeBody reads a JSON request body of up to 1 MB into v; on failure it answers 400 (413 when too large) and returns false.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeBodyMax(w, r, v, defaultBodyLimit)
}

// decodeBodyMax is decodeBody with its own size limit (sign-in routes, for example, take a few hundred bytes).
func decodeBodyMax(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	err := readJSON(r, w, v, max)
	if err == nil {
		return true
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}
	writeError(w, http.StatusBadRequest, "invalid request body")
	return false
}
