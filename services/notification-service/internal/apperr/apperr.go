// Package apperr описывает ошибки, которые обработчики возвращают клиенту.
// httpx.WriteError превращает их в JSON формата спеки.
package apperr

import "net/http"

type APIError struct {
	Status  int
	Code    string
	Message string // уходит клиенту
	Err     error  // причина, только для логов
}

func (e *APIError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Message
}

func (e *APIError) Unwrap() error { return e.Err }

func BadRequest(msg string) error {
	return &APIError{Status: http.StatusBadRequest, Code: "VALIDATION_ERROR", Message: msg}
}

func NotAuthorized(msg string) error {
	return &APIError{Status: http.StatusUnauthorized, Code: "UNAUTHENTICATED", Message: msg}
}

func Forbidden(msg string) error {
	return &APIError{Status: http.StatusForbidden, Code: "FORBIDDEN", Message: msg}
}

func NotFound(msg string) error {
	return &APIError{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: msg}
}

func Conflict(msg string) error {
	return &APIError{Status: http.StatusConflict, Code: "CONFLICT", Message: msg}
}

func TooLarge(msg string) error {
	return &APIError{Status: http.StatusRequestEntityTooLarge, Code: "FILE_TOO_LARGE", Message: msg}
}

func UnsupportedType(msg string) error {
	return &APIError{Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE", Message: msg}
}

func Internal(err error) error {
	return &APIError{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: "Server error", Err: err}
}

// Dependency — недоступна зависимость (БД, MinIO, auth). Причина пишется в лог,
// клиент видит только msg.
func Dependency(msg string, err error) error {
	return &APIError{Status: http.StatusServiceUnavailable, Code: "DEPENDENCY_UNAVAILABLE", Message: msg, Err: err}
}
