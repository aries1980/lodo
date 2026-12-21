package logseq

import "fmt"

// APIError is an unsuccessful HTTP response, with its status separate from any
// safe diagnostic phrase; Message never carries a response body.
type APIError struct {
	StatusCode int
	Method     string
	Status     string
	Message    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("logseq api: %s: HTTP %s: %s", e.Method, e.Status, e.Message)
	}
	return fmt.Sprintf("logseq api: %s: HTTP %s", e.Method, e.Status)
}
