package apperr

import (
	"errors"
	"net/http"
	"testing"
)

func TestConstructors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"BadRequest", BadRequest("x"), http.StatusBadRequest, "VALIDATION_ERROR"},
		{"NotAuthorized", NotAuthorized("x"), http.StatusUnauthorized, "UNAUTHENTICATED"},
		{"Forbidden", Forbidden("x"), http.StatusForbidden, "FORBIDDEN"},
		{"NotFound", NotFound("x"), http.StatusNotFound, "NOT_FOUND"},
		{"Conflict", Conflict("x"), http.StatusConflict, "CONFLICT"},
		{"ContentSize", ContentSize("x"), http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE"},
		{"MediaType", MediaType("x"), http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE"},
		{"Dependency", Dependency("x"), http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE"},
		{"Internal", Internal(errors.New("db down")), http.StatusInternalServerError, "INTERNAL_ERROR"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var apiErr *APIError
			if !errors.As(c.err, &apiErr) {
				t.Fatalf("ожидали *APIError, получили %T", c.err)
			}
			if apiErr.Status != c.status || apiErr.Code != c.code {
				t.Fatalf("получили %d %s, ожидали %d %s", apiErr.Status, apiErr.Code, c.status, c.code)
			}
		})
	}
}

func TestInternal_HidesCauseFromClientButKeepsIt(t *testing.T) {
	cause := errors.New("connection refused")
	err := Internal(cause)

	var apiErr *APIError
	errors.As(err, &apiErr)
	if apiErr.Message != "Server error" {
		t.Errorf("Message = %q: клиент не должен видеть внутреннюю ошибку", apiErr.Message)
	}
	if !errors.Is(err, cause) {
		t.Error("errors.Is не находит причину: Unwrap не работает")
	}
	if err.Error() != cause.Error() {
		t.Errorf("Error() = %q, ожидали текст причины для логов", err.Error())
	}
}
