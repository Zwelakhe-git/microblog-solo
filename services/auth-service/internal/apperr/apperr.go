package apperr

import (
	"net/http"
)
type APIError struct {
	Status  int
	Code    string
	Message string
	Err     error
}


func (e *APIError) Error() string {
	message := e.Message
	if e.Err != nil {
		message = e.Err.Error()
	}
	return message
}
func (e *APIError) Unwrap() error { return e.Err }

func NotAuthorized(msg string) error {
	return &APIError{Status: http.StatusUnauthorized, Code: "UNAUTHENTICATED", Message: msg}
}
func Forbidden(msg string) error {
	return &APIError{Status: http.StatusForbidden, Code: "FORBIDDEN", Message:  msg}
}
func Conflict(msg string) error {
	return &APIError{Status: http.StatusConflict, Code: "CONFLICT", Message: msg}
}
func ContentSize(msg string) error {
	return &APIError{Status: http.StatusRequestEntityTooLarge, Code: "FILE_TOO_LARGE", Message: msg}
}
func MediaType(msg string) error {
	return &APIError{Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE", Message: msg}
}
func RequestRate(msg string) error {
	return &APIError{Status: http.StatusTooManyRequests, Code: "LOGIN_RATE_LIMITED", Message: msg}
}
func Dependency(msg string) error {
	return &APIError{Status: http.StatusServiceUnavailable, Code: "DEPENDENCY_UNAVAILABLE", Message:  msg}
}
func Internal(err error) error {
	return &APIError{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: "Server error", Err: err}
}
func NotFound(msg string) error {
	return &APIError{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: msg}
}
func BadRequest(msg string) error {
	return &APIError{Status: http.StatusBadRequest, Code: "VALIDATION_ERROR", Message: msg}
}
