package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type posts interface {
	create(context.Context, uuid.UUID, string) (post, error)
	get(context.Context, uuid.UUID) (post, error)
}

type postAPI struct {
	posts    posts
	validate func(context.Context, string) (uuid.UUID, error)
}

func (api postAPI) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/posts", api.create)
	mux.HandleFunc("GET /api/v1/posts/{postId}", api.get)
}

func (api postAPI) create(w http.ResponseWriter, r *http.Request) {
	authorID, err := api.validate(r.Context(), r.Header.Get("Authorization"))
	switch {
	case errors.Is(err, errUnauthenticated):
		writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required")
		return
	case errors.Is(err, errForbidden):
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Account is not active")
		return
	case err != nil:
		slog.ErrorContext(r.Context(), "validate session", "error", err)
		writeError(w, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Authentication unavailable")
		return
	}

	var input struct {
		Text     string   `json:"text"`
		MediaIDs []string `json:"media_ids"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Expected one JSON object")
		return
	}
	if strings.TrimSpace(input.Text) == "" || utf8.RuneCountInString(input.Text) > 2000 || strings.ContainsRune(input.Text, '\x00') {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Text must contain 1 to 2000 characters")
		return
	}
	if len(input.MediaIDs) != 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Attachments are not supported")
		return
	}

	p, err := api.posts.create(r.Context(), authorID, input.Text)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Account is not active")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "create post", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not create post")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (api postAPI) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("postId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Post not found")
		return
	}
	p, err := api.posts.get(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Post not found")
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "get post", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not read post")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{
		"code": code, "message": message, "trace_id": uuid.NewString(),
	}})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}
