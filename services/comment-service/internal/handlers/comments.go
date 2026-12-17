package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"comment_service/internal/apperr"
	"comment_service/internal/httpx"
	"comment_service/internal/models"
	"comment_service/internal/reqctx"
	"comment_service/internal/schemas"
	"comment_service/internal/store"

	"github.com/google/uuid"
)

const (
	maxCommentTextLen = 500
	maxBodyBytes      = 1 << 20
)

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return apperr.BadRequest("invalid json")
	}
	return nil
}

func currentUser(r *http.Request) (*uuid.UUID, error) {
	me := reqctx.UserId(r.Context())
	if me == nil {
		return nil, apperr.NotAuthorized("authentication required")
	}
	return me, nil
}

// normalizeText trims the text and validates the length.
func normalizeText(text *string, required bool) (string, error) {
	if text == nil {
		if required {
			return "", apperr.BadRequest("text is required")
		}
		return "", nil
	}
	trimmed := strings.TrimSpace(*text)
	if trimmed == "" {
		if required {
			return "", apperr.BadRequest("text is required")
		}
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxCommentTextLen {
		return "", apperr.BadRequest("text must not exceed 500 characters")
	}
	return trimmed, nil
}

func toCommentRead(c store.CommentRow) schemas.CommentRead {
	return schemas.CommentRead{
		ID:     c.ID,
		PostID: c.PostID,
		Author: schemas.Author{
			ID:        c.AuthorID,
			Username:  c.AuthorName,
			AvatarURL: c.AuthorAvatar,
		},
		ParentID:      c.ParentID,
		ReplyToUserID: c.ReplyToUserID,
		Text:          c.Text,
		IsDeleted:     c.Status == string(models.StatusDeleted),
		LikesCount:    c.LikesCount,
		RepliesCount:  c.RepliesCount,
		CreatedAt:     c.CreatedAt,
		UpdatedAt:     c.UpdatedAt,
	}
}

// decorateComments converts store rows and fills is_liked for the current user.
// Anonymous readers get is_liked = false.
func decorateComments(ctx context.Context, viewer *uuid.UUID, rows []store.CommentRow) ([]schemas.CommentRead, error) {
	items := make([]schemas.CommentRead, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		items = append(items, toCommentRead(row))
		ids = append(ids, row.ID)
	}
	if viewer == nil || len(ids) == 0 {
		return items, nil
	}

	liked, err := store.LikedBy(ctx, *viewer, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].IsLiked = liked[items[i].ID]
	}
	return items, nil
}

func parseCursor(r *http.Request) (*store.Cursor, error) {
	raw := r.URL.Query().Get("cursor")
	if raw == "" {
		return nil, nil
	}
	cursor, err := store.DecodeCursor(raw)
	if err != nil {
		return nil, apperr.BadRequest("invalid cursor")
	}
	return &cursor, nil
}

// requireActivePost answers 404 unless the post exists and is active.
func requireActivePost(r *http.Request, postID uuid.UUID) error {
	status, err := store.GetPostStatus(r.Context(), postID)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("Post not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if status != string(models.StatusActive) {
		return apperr.NotFound("Post not found")
	}
	return nil
}

func CreateComment(w http.ResponseWriter, r *http.Request) error {
	me, err := currentUser(r)
	if err != nil {
		return err
	}
	postID, err := uuid.Parse(r.PathValue("postId"))
	if err != nil {
		return apperr.BadRequest("invalid post id")
	}

	var input schemas.CreateCommentRequest
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	text, err := normalizeText(input.Text, true)
	if err != nil {
		return err
	}
	if err := requireActivePost(r, postID); err != nil {
		return err
	}

	comment, err := store.CreateComment(r.Context(), postID, *me, text, input.ParentID, input.ReplyToUserID)
	switch {
	case errors.Is(err, store.ErrParentNotFound):
		return apperr.BadRequest("parent comment not found")
	case errors.Is(err, store.ErrParentDeleted):
		return apperr.BadRequest("parent comment is deleted")
	case errors.Is(err, store.ErrParentMismatch):
		return apperr.BadRequest("parent comment belongs to another post")
	case errors.Is(err, store.ErrBadReference):
		return apperr.BadRequest("reply_to_user_id does not exist")
	case err != nil:
		return apperr.Internal(err)
	}
	return httpx.WriteJSON(w, http.StatusCreated, toCommentRead(comment))
}

func ListComments(w http.ResponseWriter, r *http.Request) error {
	postID, err := uuid.Parse(r.PathValue("postId"))
	if err != nil {
		return apperr.BadRequest("invalid post id")
	}
	if err := requireActivePost(r, postID); err != nil {
		return err
	}
	return listComments(w, r, postID, nil)
}

func ListReplies(w http.ResponseWriter, r *http.Request) error {
	commentID, err := uuid.Parse(r.PathValue("commentId"))
	if err != nil {
		return apperr.BadRequest("invalid comment id")
	}
	comment, err := store.GetComment(r.Context(), commentID)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("Comment not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	return listComments(w, r, comment.PostID, &commentID)
}

func listComments(w http.ResponseWriter, r *http.Request, postID uuid.UUID, parentID *uuid.UUID) error {
	limit, err := httpx.ParseLimit(r)
	if err != nil {
		return apperr.BadRequest(err.Error())
	}
	cursor, err := parseCursor(r)
	if err != nil {
		return err
	}
	comments, err := store.ListComments(r.Context(), postID, parentID, limit+1, cursor)
	if err != nil {
		return apperr.Internal(err)
	}
	hasMore := len(comments) > limit
	if hasMore {
		comments = comments[:limit]
	}

	items, err := decorateComments(r.Context(), reqctx.UserId(r.Context()), comments)
	if err != nil {
		return apperr.Internal(err)
	}

	var next *string
	if hasMore && len(comments) > 0 {
		last := comments[len(comments)-1]
		encoded := store.EncodeCursor(store.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		next = &encoded
	}
	return httpx.WriteJSON(w, http.StatusOK, schemas.CommentPage{Items: items, NextCursor: next})
}

// loadOwnComment verifies that the current user authored the comment.
func loadOwnComment(r *http.Request, id uuid.UUID) (store.Owner, error) {
	me, err := currentUser(r)
	if err != nil {
		return store.Owner{}, err
	}
	owner, err := store.GetCommentOwner(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return store.Owner{}, apperr.NotFound("Comment not found")
	}
	if err != nil {
		return store.Owner{}, apperr.Internal(err)
	}
	if owner.Status == string(models.StatusDeleted) {
		return store.Owner{}, apperr.NotFound("Comment not found")
	}
	if owner.AuthorID != *me {
		return store.Owner{}, apperr.Forbidden("comment belongs to another user")
	}
	return owner, nil
}

func UpdateComment(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("commentId"))
	if err != nil {
		return apperr.BadRequest("invalid comment id")
	}
	var input schemas.UpdateCommentRequest
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	text, err := normalizeText(input.Text, true)
	if err != nil {
		return err
	}
	if _, err := loadOwnComment(r, id); err != nil {
		return err
	}

	comment, err := store.UpdateComment(r.Context(), id, text)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("Comment not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	items, err := decorateComments(r.Context(), reqctx.UserId(r.Context()), []store.CommentRow{comment})
	if err != nil {
		return apperr.Internal(err)
	}
	return httpx.WriteJSON(w, http.StatusOK, items[0])
}

func DeleteComment(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("commentId"))
	if err != nil {
		return apperr.BadRequest("invalid comment id")
	}
	if _, err := loadOwnComment(r, id); err != nil {
		return err
	}
	if err := store.DeleteComment(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return apperr.NotFound("Comment not found")
		}
		return apperr.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func LikeComment(w http.ResponseWriter, r *http.Request) error {
	me, err := currentUser(r)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("commentId"))
	if err != nil {
		return apperr.BadRequest("invalid comment id")
	}
	owner, err := store.GetCommentOwner(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("Comment not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if owner.Status == string(models.StatusDeleted) {
		return apperr.NotFound("Comment not found")
	}
	if err := store.LikeComment(r.Context(), *me, id); err != nil {
		if errors.Is(err, store.ErrBadReference) {
			return apperr.NotFound("Comment not found")
		}
		return apperr.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func UnlikeComment(w http.ResponseWriter, r *http.Request) error {
	me, err := currentUser(r)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("commentId"))
	if err != nil {
		return apperr.BadRequest("invalid comment id")
	}
	owner, err := store.GetCommentOwner(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("Comment not found")
	}
	if err != nil {
		return apperr.Internal(err)
	}
	if owner.Status == string(models.StatusDeleted) {
		return apperr.NotFound("Comment not found")
	}
	if err := store.UnlikeComment(r.Context(), *me, id); err != nil {
		return apperr.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
