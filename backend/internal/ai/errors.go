package ai

import (
	"errors"
	"fmt"
	"net/http"
)

// Failure classes. The user sees the class, never the provider's raw reply (it can echo request content).
const (
	ClassAuth        = "auth"
	ClassQuota       = "quota"
	ClassNotFound    = "not_found"
	ClassBadRequest  = "bad_request"
	ClassUnavailable = "unavailable"
	ClassNetwork     = "network"
	ClassMalformed   = "malformed"
)

// ProviderError is a failed call to a provider.
type ProviderError struct {
	Class  string
	Status int
}

func (e *ProviderError) Error() string {
	switch e.Class {
	case ClassAuth:
		return "the provider refused the API key"
	case ClassQuota:
		return "the provider's rate limit or quota was reached"
	case ClassNotFound:
		return "the provider does not know that model or address"
	case ClassBadRequest:
		return "the provider rejected the request (check the model name)"
	case ClassUnavailable:
		return "the provider is not available right now"
	case ClassMalformed:
		return "the provider sent an answer that could not be read"
	default:
		return "the provider could not be reached"
	}
}

func statusError(status int) error {
	class := ClassUnavailable
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		class = ClassAuth
	case status == http.StatusTooManyRequests || status == http.StatusPaymentRequired:
		class = ClassQuota
	case status == http.StatusNotFound:
		class = ClassNotFound
	case status >= 400 && status < 500:
		class = ClassBadRequest
	}
	return &ProviderError{Class: class, Status: status}
}

// IsClass reports whether err is a ProviderError of the given class.
func IsClass(err error, class string) bool {
	var pe *ProviderError
	return errors.As(err, &pe) && pe.Class == class
}

func networkError(err error) error {
	if err == nil {
		return nil
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		return err
	}
	return fmt.Errorf("%w", &ProviderError{Class: ClassNetwork})
}
