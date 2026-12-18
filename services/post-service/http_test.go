package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type memoryPosts struct{ saved post }

func (s *memoryPosts) create(_ context.Context, authorID uuid.UUID, text string) (post, error) {
	s.saved = post{ID: uuid.New(), Author: author{ID: authorID}, Text: &text, Media: []media{}}
	return s.saved, nil
}

func (s *memoryPosts) get(_ context.Context, id uuid.UUID) (post, error) {
	if id != s.saved.ID {
		return post{}, pgx.ErrNoRows
	}
	return s.saved, nil
}

func TestTextPostEndpoints(t *testing.T) {
	authorID := uuid.New()
	store := &memoryPosts{}
	api := postAPI{posts: store, validate: func(_ context.Context, authorization string) (uuid.UUID, error) {
		if authorization != "Bearer valid" {
			return uuid.Nil, errUnauthenticated
		}
		return authorID, nil
	}}
	mux := http.NewServeMux()
	api.routes(mux)
	request := func(method, path, body, authorization string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", authorization)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	const path = "/api/v1/posts"
	if w := request("POST", path, `{"text":"Привет"}`, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous creation: got %d", w.Code)
	}
	for _, body := range []string{
		`{"text":"   "}`, `{"text":"post","media_ids":["123"]}`, `{"text":"post"} {}`,
		`{"text":"` + strings.Repeat("я", 2001) + `"}`,
	} {
		if w := request("POST", path, body, "Bearer valid"); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid creation: got %d", w.Code)
		}
	}
	text := strings.Repeat("я", 2000)
	w := request("POST", path, `{"text":"`+text+`","author_id":"ignored"}`, "Bearer valid")
	if w.Code != http.StatusCreated {
		t.Fatalf("create got %d: %s", w.Code, w.Body)
	}
	var created post
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Author.ID != authorID || created.Text == nil || *created.Text != text || created.Media == nil {
		t.Fatalf("unexpected post response for %s", created.ID)
	}
	if w := request("GET", path+"/"+created.ID.String(), "", ""); w.Code != http.StatusOK {
		t.Fatalf("read got %d: %s", w.Code, w.Body)
	}
	if w := request("GET", path+"/"+uuid.NewString(), "", ""); w.Code != http.StatusNotFound {
		t.Fatalf("missing post got %d", w.Code)
	}
}
