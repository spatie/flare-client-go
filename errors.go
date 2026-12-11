package flare

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrQueueFull is passed to the error handler when a report is dropped
// because too many reports wait to be sent.
var ErrQueueFull = errors.New("flare: queue is full, report dropped")

// ErrNoKey is returned by [Client.SendTestReport] when the client has no
// API key.
var ErrNoKey = errors.New("flare: no API key is set")

// HTTPError is passed to the error handler when Flare refuses an error
// report or logs, and returned by [Client.SendTestReport]. Find it with
// [errors.As]. A status of 401 or 403 means
// the API key is wrong.
//
// Refused traces give an error from the OpenTelemetry exporter instead.
type HTTPError struct {
	// Path is the API path, such as "/v1/errors".
	Path       string
	StatusCode int
	// Body is the start of Flare's answer.
	Body string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("flare: sending to %s: %d %s: %s", e.Path, e.StatusCode, http.StatusText(e.StatusCode), e.Body)
}
