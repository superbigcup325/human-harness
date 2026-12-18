package workbenchapi

import (
	"errors"
	"fmt"
	"net/http"
)

// FailureKind tells a caller which recovery action to offer. Diagnostics never
// include the remote response body, origin, subject or credentials.
type FailureKind uint8

const (
	FailureUnknown FailureKind = iota
	FailureQuery
	FailureCredentials
	FailureForbidden
	FailureRateLimited
	FailureUnavailable
	FailureProtocol
)

type queryFailure struct {
	kind FailureKind
	text string
}

func (e *queryFailure) Error() string { return e.text }

func failure(kind FailureKind, text string) error { return &queryFailure{kind, text} }

// ClassifyFailure also recognizes wrapped Query errors. A missing or unrelated
// error must not be confused with an authentication or permission decision.
func ClassifyFailure(err error) FailureKind {
	var e *queryFailure
	if errors.As(err, &e) {
		return e.kind
	}
	return FailureUnknown
}

func httpFailure(status int) error {
	kind := FailureProtocol
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		kind = FailureQuery
	case status == http.StatusUnauthorized:
		kind = FailureCredentials
	case status == http.StatusForbidden:
		kind = FailureForbidden
	case status == http.StatusTooManyRequests:
		kind = FailureRateLimited
	case status == http.StatusRequestTimeout || status >= 500 && status <= 599:
		kind = FailureUnavailable
	}
	return failure(kind, fmt.Sprintf("workbench provider returned HTTP %d", status))
}
