package middleware

import (
	"comment_service/internal/apperr"
	"comment_service/internal/auth"
	"comment_service/internal/httpx"
	"comment_service/internal/reqctx"
	"errors"
	"net/http"
	"strings"
)

func RequireAuth(validator *auth.Validator, next http.Handler) http.Handler {
	return authenticate(validator, next, true)
}

// OptionalAuth validates Authorization when it is present and lets anonymous
// requests through. Invalid or revoked tokens still get 401.
func OptionalAuth(validator *auth.Validator, next http.Handler) http.Handler {
	return authenticate(validator, next, false)
}

func authenticate(validator *auth.Validator, next http.Handler, required bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		if strings.TrimSpace(header) == "" {
			if required {
				httpx.WriteError(w, r, apperr.NotAuthorized("missing token"))
			} else {
				next.ServeHTTP(w, r)
			}
			return
		}

		userID, err := validator.Validate(r.Context(), header)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrUnauthenticated):
				httpx.WriteError(w, r, apperr.NotAuthorized("Invalid token"))
			case errors.Is(err, auth.ErrForbidden):
				httpx.WriteError(w, r, apperr.Forbidden("Account is not active"))
			default:
				httpx.WriteError(w, r, apperr.Dependency("Authentication unavailable"))
			}
			return
		}

		reqctx.SetUserId(r.Context(), &userID)
		if _, token, ok := strings.Cut(header, " "); ok {
			reqctx.SetToken(r.Context(), token)
		}
		next.ServeHTTP(w, r)
	})
}
