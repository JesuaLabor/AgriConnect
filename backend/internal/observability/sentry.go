// Package observability reports crashes to Sentry when SENTRY_DSN is set, and sends nothing otherwise. What is sent is cut down first: no
// request body, headers, cookies, query string, user, server name or breadcrumbs, and e-mail addresses, phone numbers and tokens in the
// messages are masked. The route and the stack trace are what remain: enough to find the bug, not enough to learn about a person.
package observability

import (
	"net/http"
	"time"

	"github.com/agriconnect/backend/internal/logmask"
	"github.com/getsentry/sentry-go"
	sentryhttp "github.com/getsentry/sentry-go/http"
)

var enabled bool

// Init starts Sentry for dsn (empty = off). It returns a function that sends what is still queued; call it before the process exits.
func Init(dsn, environment string) (flush func(), err error) {
	if dsn == "" {
		return func() {}, nil
	}
	err = sentry.Init(sentry.ClientOptions{
		Dsn: dsn, Environment: environment, AttachStacktrace: true,
		// Collect nothing about the request in the first place (Scrub below is the second lock).
		DataCollection: &sentry.DataCollection{
			UserInfo:    sentry.Set(false),
			Cookies:     &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
			QueryParams: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
			HTTPHeaders: &sentry.HeaderCollectionConfig{Request: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff}, Response: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff}},
			HTTPBodies:  []sentry.BodyType{},
		},
		BeforeSend:       func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event { return Scrub(e) },
		BeforeBreadcrumb: func(*sentry.Breadcrumb, *sentry.BreadcrumbHint) *sentry.Breadcrumb { return nil },
	})
	if err != nil {
		return func() {}, err
	}
	enabled = true
	return func() { sentry.Flush(2 * time.Second) }, nil
}

// Scrub removes everything about the request and the person from an event and masks personal data in the texts that stay.
func Scrub(e *sentry.Event) *sentry.Event {
	if e.Request != nil {
		e.Request = &sentry.Request{Method: e.Request.Method} // the method only: not the address, query, headers, cookies or body
	}
	e.User = sentry.User{}
	e.ServerName = ""
	e.Breadcrumbs = nil
	e.Contexts = nil
	e.Transaction = logmask.Mask(e.Transaction)
	e.Threads = nil
	e.Message = logmask.Mask(e.Message)
	for i := range e.Exception {
		e.Exception[i].Value = logmask.Mask(e.Exception[i].Value)
	}
	for k := range e.Tags {
		if k != "route" && k != "environment" {
			delete(e.Tags, k)
		}
	}
	return e
}

// Middleware reports a panic to Sentry and then lets it continue to the recoverer (which answers 500 and logs it). With Sentry off it
// does nothing.
func Middleware(next http.Handler) http.Handler {
	if !enabled {
		return next
	}
	return sentryhttp.New(sentryhttp.Options{Repanic: true}).Handle(next)
}
