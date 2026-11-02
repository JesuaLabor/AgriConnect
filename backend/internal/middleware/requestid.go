package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// RequestID names every request: a caller's own X-Request-ID is kept only when it is a plain token (it ends up in the log and the
// audit trail, so it must not carry anything else); otherwise a fresh random one is made. The id is echoed in the X-Request-ID
// response header, which the error answers and the clients quote, and chi's GetReqID reads it from the context.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !validRequestID.MatchString(id) {
			var b [12]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chimiddleware.RequestIDKey, id)))
	})
}
