package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"comment_service/internal/apperr"
	"comment_service/internal/reqctx"

	"github.com/google/uuid"
)

// These tests cover input validation that must happen before the DB is
// touched. If a handler reaches store, the test panics on a nil pool —
// which means the validation sits in the wrong place.

func newRequest(method, target, body string, pathValues map[string]string, me *uuid.UUID) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range pathValues {
		r.SetPathValue(k, v)
	}
	ctx, h := reqctx.New(r.Context())
	h.UserID = me
	return r.WithContext(ctx)
}

func wantStatus(t *testing.T, err error, status int) {
	t.Helper()
	var apiErr *apperr.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *apperr.APIError with status %d, got %v", status, err)
	}
	if apiErr.Status != status {
		t.Fatalf("status = %d (%q), expected %d", apiErr.Status, apiErr.Message, status)
	}
}

func TestCreateCommentValidation(t *testing.T) {
	me := uuid.New()
	postID := uuid.New()
	longText := strings.Repeat("я", 501)

	cases := []struct {
		name string
		body string
	}{
		{"invalid json", `{"text":`},
		{"unknown field", `{"text":"ok","author_id":"x"}`},
		{"missing text", `{}`},
		{"blank text", `{"text":"   "}`},
		{"text too long", `{"text":"` + longText + `"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newRequest(http.MethodPost, "/api/v1/posts/"+postID.String()+"/comments",
				tc.body, map[string]string{"postId": postID.String()}, &me)
			wantStatus(t, CreateComment(httptest.NewRecorder(), req), http.StatusBadRequest)
		})
	}
}

func TestUpdateCommentValidation(t *testing.T) {
	me := uuid.New()
	id := uuid.New()

	req := newRequest(http.MethodPatch, "/api/v1/comments/"+id.String(),
		`{}`, map[string]string{"commentId": id.String()}, &me)
	wantStatus(t, UpdateComment(httptest.NewRecorder(), req), http.StatusBadRequest)
}

func TestHandlersRejectBadIDs(t *testing.T) {
	me := uuid.New()
	cases := []struct {
		name    string
		handler func(http.ResponseWriter, *http.Request) error
		req     *http.Request
	}{
		{"CreateComment: bad post id", CreateComment,
			newRequest(http.MethodPost, "/api/v1/posts/abc/comments", `{"text":"hi"}`,
				map[string]string{"postId": "abc"}, &me)},
		{"ListComments: bad post id", ListComments,
			newRequest(http.MethodGet, "/api/v1/posts/abc/comments", "",
				map[string]string{"postId": "abc"}, nil)},
		{"ListReplies: bad comment id", ListReplies,
			newRequest(http.MethodGet, "/api/v1/comments/abc/replies", "",
				map[string]string{"commentId": "abc"}, nil)},
		{"UpdateComment: bad id", UpdateComment,
			newRequest(http.MethodPatch, "/api/v1/comments/abc", `{"text":"hi"}`,
				map[string]string{"commentId": "abc"}, &me)},
		{"DeleteComment: bad id", DeleteComment,
			newRequest(http.MethodDelete, "/api/v1/comments/abc", "",
				map[string]string{"commentId": "abc"}, &me)},
		{"LikeComment: bad id", LikeComment,
			newRequest(http.MethodPut, "/api/v1/comments/abc/like", "",
				map[string]string{"commentId": "abc"}, &me)},
		{"UnlikeComment: bad id", UnlikeComment,
			newRequest(http.MethodDelete, "/api/v1/comments/abc/like", "",
				map[string]string{"commentId": "abc"}, &me)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, tc.handler(httptest.NewRecorder(), tc.req), http.StatusBadRequest)
		})
	}
}

func TestProtectedHandlersRequireUser(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name    string
		handler func(http.ResponseWriter, *http.Request) error
		req     *http.Request
	}{
		{"CreateComment", CreateComment,
			newRequest(http.MethodPost, "/api/v1/posts/"+id.String()+"/comments", `{"text":"hi"}`,
				map[string]string{"postId": id.String()}, nil)},
		{"UpdateComment", UpdateComment,
			newRequest(http.MethodPatch, "/api/v1/comments/"+id.String(), `{"text":"hi"}`,
				map[string]string{"commentId": id.String()}, nil)},
		{"DeleteComment", DeleteComment,
			newRequest(http.MethodDelete, "/api/v1/comments/"+id.String(), "",
				map[string]string{"commentId": id.String()}, nil)},
		{"LikeComment", LikeComment,
			newRequest(http.MethodPut, "/api/v1/comments/"+id.String()+"/like", "",
				map[string]string{"commentId": id.String()}, nil)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantStatus(t, tc.handler(httptest.NewRecorder(), tc.req), http.StatusUnauthorized)
		})
	}
}
