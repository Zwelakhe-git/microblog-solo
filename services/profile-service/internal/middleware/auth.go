package middleware

import (
	"errors"
	"net/http"
	"profile_service/internal/apperr"
	"profile_service/internal/auth"
	"profile_service/internal/httpx"
	"profile_service/internal/models"
	"profile_service/internal/reqctx"
	"profile_service/internal/store"
	"strings"
)

func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(header, "Bearer ")

		if token == "" || !found {
			httpx.WriteError(w, r, apperr.NotAuthorized("missing token"))
			return
		}
		payload, err := auth.VerifyToken(token)

		if err != nil {
			httpx.WriteError(w, r, apperr.NotAuthorized("Invalid token: "+err.Error()))
			return
		}
		loggedOut, err := auth.LoggedOut(r.Context(), payload.Jti)
		if err != nil {
			httpx.WriteError(w, r, apperr.Dependency(err.Error()))
			return
		}
		if loggedOut {
			httpx.WriteError(w, r, apperr.NotAuthorized("Invalid token: logged out"))
			return
		}
		if _, err = store.GetUser(r.Context(), payload.UserID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				httpx.WriteError(w, r, apperr.NotAuthorized("Unauthorized"))
			} else {
				httpx.WriteError(w, r, apperr.Internal(err))
			}
			return
		}
		reqctx.SetUserId(r.Context(), &payload.UserID)
		reqctx.SetToken(r.Context(), token)
		next.ServeHTTP(w, r)
	})
}

func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userId := reqctx.UserId(r.Context())
		if userId == nil {
			httpx.WriteError(w, r, apperr.NotAuthorized("authentication required"))
			return
		}

		user, err := store.GetUser(r.Context(), *userId)
		if errors.Is(err, store.ErrNotFound) {
			httpx.WriteError(w, r, apperr.NotAuthorized("authentication required"))
			return
		}
		if err != nil {
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		if user.Role != models.RoleAdmin {
			httpx.WriteError(w, r, apperr.Forbidden("forbidden"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
