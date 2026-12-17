package handlers

import (
	"auth_service/internal/apperr"
	"auth_service/internal/httpx"
	"auth_service/internal/reqctx"
	"auth_service/internal/store"
	"errors"
	"net/http"

	"github.com/google/uuid"
)

func ValidateSession(w http.ResponseWriter, r *http.Request) error {
	id := reqctx.UserId(r.Context())
	if id == nil {
		return apperr.NotAuthorized("Authentication required")
	}
	user, err := store.GetUser(r.Context(), *id)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotAuthorized("Account not found")
	}
	if err != nil {
		return apperr.Dependency("Account lookup unavailable")
	}
	if user.Status != "active" {
		return apperr.Forbidden("Account is not active")
	}
	return httpx.WriteJSON(w, http.StatusOK, struct {
		UserID uuid.UUID `json:"user_id"`
	}{UserID: user.ID})
}
