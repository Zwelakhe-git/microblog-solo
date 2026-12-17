package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"profile_service/internal/apperr"
	"profile_service/internal/httpx"
	"profile_service/internal/reqctx"
	"profile_service/internal/schemas"
	"profile_service/internal/store"

	"github.com/google/uuid"
)

func GetUser(w http.ResponseWriter, r *http.Request) error {
	userID, err := uuid.Parse(r.PathValue("userId"))

	if err != nil {
		return apperr.BadRequest("Invalid user id")
	}
	user, err := store.GetUser(r.Context(), userID)

	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("User not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}

	return httpx.WriteJSON(w, http.StatusOK, user)
}

func EditProfile(w http.ResponseWriter, r *http.Request) error {
	var input schemas.UpdateProfileRequest = schemas.UpdateProfileRequest{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		return apperr.BadRequest("Invalid json")
	}
	userId := reqctx.UserId(r.Context())
	if input.Username != nil {
		store.UpdateUsername(r.Context(), *userId, *input.Username)
	}
	if input.Bio != nil {
		store.UpdateBio(r.Context(), *userId, *input.Bio)
	}
	if input.Location != nil {
		store.UpdateLocation(r.Context(), *userId, *input.Location)
	}
	user, err := store.GetUser(r.Context(), *userId)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.WriteJSON(w, http.StatusOK, user)
}

func UploadAvatar(w http.ResponseWriter, r *http.Request) error {
	userId := reqctx.UserId(r.Context())
	var input struct {
		MediaId string `jsong:"media_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		return apperr.BadRequest("Invalid json")
	}
	user,err := store.GetUser(r.Context(), *userId)
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.WriteJSON(w, http.StatusOK, user)
}

func DeleteAccount(w http.ResponseWriter, r *http.Request) error {
	userId := reqctx.UserId(r.Context())
	err := store.DeleteAccount(r.Context(), *userId)

	if err != nil {
		return apperr.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func ListFollowers(w http.ResponseWriter, r *http.Request) error {
	userId, err := uuid.Parse(r.PathValue("userId"))

	if err != nil {
		return apperr.BadRequest("Invalid user id")
	}
	limit, err := httpx.ParseLimit(r)
	if err != nil {
		return apperr.BadRequest(err.Error())
	}
	var output struct {
		Items      []schemas.UserSummary `json:"items"`
		NextCursor *string               `json:"next_cursor"`
	}
	followers, err := store.ListFollow(r.Context(), userId, limit, false)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("User not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	output.Items = followers
	return httpx.WriteJSON(w, http.StatusOK, output)
}

func ListFollowing(w http.ResponseWriter, r *http.Request) error {
	userId, err := uuid.Parse(r.PathValue("userId"))

	if err != nil {
		return apperr.BadRequest("Invalid user id")
	}

	limit, err := httpx.ParseLimit(r)
	if err != nil {
		return apperr.BadRequest(err.Error())
	}

	var output struct {
		Items      []schemas.UserSummary `json:"items"`
		NextCursor *string               `json:"next_cursor"`
	}
	followers, err := store.ListFollow(r.Context(), userId, limit, true)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("User not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	output.Items = followers
	return httpx.WriteJSON(w, http.StatusOK, output)
}

func Follow(w http.ResponseWriter, r *http.Request) error {
	userId := reqctx.UserId(r.Context())
	followingId, err := uuid.Parse(r.PathValue("userId"))
	if err != nil {
		return apperr.BadRequest("Invalid user id")
	}
	if followingId == *userId {
		return apperr.BadRequest("Cannot subscribe to yourself")
	}
	if err := store.Follow(r.Context(), *userId, followingId); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return apperr.NotFound("User not found")
		}
		return apperr.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func Unfollow(w http.ResponseWriter, r *http.Request) error {
	userId := reqctx.UserId(r.Context())
	followingId, err := uuid.Parse(r.PathValue("userId"))
	if err != nil {
		return apperr.BadRequest("Invalid user id")
	}

	if err := store.Unfollow(r.Context(), *userId, followingId); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return apperr.NotFound("User not found")
		}
		return apperr.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
