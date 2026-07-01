package egnyte

import "fmt"

// APIError is a non-2xx (or throttle) response from the Egnyte API.
// MasheryErrorCode carries the X-Mashery-Error-Code header when present.
type APIError struct {
	Status           int
	Message          string
	MasheryErrorCode string
}

func (e *APIError) Error() string {
	if e.MasheryErrorCode != "" {
		return fmt.Sprintf("egnyte: http %d: %s (%s)", e.Status, e.Message, e.MasheryErrorCode)
	}
	return fmt.Sprintf("egnyte: http %d: %s", e.Status, e.Message)
}
