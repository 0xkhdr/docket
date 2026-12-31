package jira

import (
	"fmt"
	"net/http"
	"strconv"
	"time"
)

type ErrorKind string

const (
	InvalidInput     ErrorKind = "invalid input"
	Forbidden        ErrorKind = "authentication or permission denied"
	NotFound         ErrorKind = "issue not found or not visible"
	RateLimited      ErrorKind = "rate limited"
	Unavailable      ErrorKind = "service unavailable"
	UnexpectedStatus ErrorKind = "unexpected HTTP status"
	InvalidResponse  ErrorKind = "invalid response"
	ResponseTooLarge ErrorKind = "response exceeds size limit"
)

// Error contains only safe metadata: no upstream body, URLs, or credentials.
type Error struct {
	Kind       ErrorKind
	StatusCode int
	RetryAfter time.Duration
	cause      error
}

func (e *Error) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("jira: %s (HTTP %d)", e.Kind, e.StatusCode)
	}
	return "jira: " + string(e.Kind)
}

// Unwrap exposes only standard context cancellation or deadline sentinels.
func (e *Error) Unwrap() error { return e.cause }

func statusError(resp *http.Response) *Error {
	e := &Error{StatusCode: resp.StatusCode, Kind: UnexpectedStatus}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		e.Kind = Forbidden
	case resp.StatusCode == 404:
		e.Kind = NotFound
	case resp.StatusCode == 429:
		e.Kind = RateLimited
		value := resp.Header.Get("Retry-After")
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
			e.RetryAfter = time.Duration(seconds) * time.Second
		} else if until, err := http.ParseTime(value); err == nil {
			e.RetryAfter = max(0, time.Until(until))
		}
	case resp.StatusCode >= 500:
		e.Kind = Unavailable
	}
	return e
}
