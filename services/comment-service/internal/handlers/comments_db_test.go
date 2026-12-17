package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"comment_service/internal/database"
	"comment_service/internal/httpx"
	"comment_service/internal/schemas"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

// Интеграционные тесты HTTP-хендлеров с настоящей БД. RequireAuth и Redis
// обходятся: user_id кладётся в контекст напрямую (как в юнит-тестах).

var handlersDBReady bool

func TestMain(m *testing.M) {
	_ = godotenv.Load("../../.env")

	if !strings.Contains(os.Getenv("POSTGRES_HOST"), "svc.cluster.local") {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := database.Connect(ctx); err == nil {
			handlersDBReady = true
		} else {
			os.Stderr.WriteString("handler DB tests: PostgreSQL unavailable, skipped: " + err.Error() + "\n")
		}
		cancel()
	}

	code := m.Run()
	database.Close()
	os.Exit(code)
}

func needHandlersDB(t *testing.T) {
	t.Helper()
	if !handlersDBReady {
		t.Skip("PostgreSQL недоступен")
	}
}

func newDBUser(t *testing.T) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	suffix := strings.ReplaceAll(id.String(), "-", "")[:12]
	username := "test_" + suffix

	_, err := database.Pool.Exec(ctx,
		`SELECT auth.register_user($1, $2, 'x', $3, NULL, NULL, NULL)`,
		id, "t"+suffix, username)
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	t.Cleanup(func() {
		if _, err := database.Pool.Exec(ctx, `DELETE FROM auth.users WHERE id = $1`, id); err != nil {
			t.Errorf("cleanup user: %v", err)
		}
	})
	return id, username
}

func newDBPost(t *testing.T, author uuid.UUID, status string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := database.Pool.Exec(context.Background(),
		`INSERT INTO post.posts (id, author_id, text, status) VALUES ($1, $2, 'test post', $3)`,
		id, author, status)
	if err != nil {
		t.Fatalf("create post: %v", err)
	}
	return id
}

func serve(h func(http.ResponseWriter, *http.Request) error, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	httpx.Adapt(h)(w, r)
	return w
}

func decodeComment(t *testing.T, w *httptest.ResponseRecorder) schemas.CommentRead {
	t.Helper()
	var c schemas.CommentRead
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
		t.Fatalf("decode comment: %v (body %s)", err, w.Body.String())
	}
	return c
}

func decodeComments(t *testing.T, w *httptest.ResponseRecorder) schemas.CommentPage {
	t.Helper()
	var page schemas.CommentPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode comment page: %v (body %s)", err, w.Body.String())
	}
	return page
}

func TestHandlerCommentFlow(t *testing.T) {
	needHandlersDB(t)
	aliceID, aliceName := newDBUser(t)
	bobID, _ := newDBUser(t)
	postID := newDBPost(t, aliceID, "active")
	postPath := map[string]string{"postId": postID.String()}

	// корневой комментарий
	w := serve(CreateComment, newRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/posts/%s/comments", postID), `{"text":"root"}`, postPath, &aliceID))
	if w.Code != http.StatusCreated {
		t.Fatalf("create root: %d %s", w.Code, w.Body.String())
	}
	root := decodeComment(t, w)
	if root.Author.Username != aliceName || root.Text != "root" || root.IsDeleted {
		t.Fatalf("root = %+v", root)
	}

	// ответ на корень
	w = serve(CreateComment, newRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/posts/%s/comments", postID),
		fmt.Sprintf(`{"text":"reply","parent_id":%q,"reply_to_user_id":%q}`, root.ID.String(), aliceID.String()),
		postPath, &bobID))
	if w.Code != http.StatusCreated {
		t.Fatalf("create reply: %d %s", w.Code, w.Body.String())
	}
	reply := decodeComment(t, w)
	if reply.ParentID == nil || *reply.ParentID != root.ID {
		t.Fatalf("reply parent = %v, want %v", reply.ParentID, root.ID)
	}

	// ответ на ответ — должен приклеиться к корню
	w = serve(CreateComment, newRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/posts/%s/comments", postID),
		fmt.Sprintf(`{"text":"nested","parent_id":%q,"reply_to_user_id":%q}`, reply.ID.String(), bobID.String()),
		postPath, &aliceID))
	if w.Code != http.StatusCreated {
		t.Fatalf("create nested: %d %s", w.Code, w.Body.String())
	}
	nested := decodeComment(t, w)
	if nested.ParentID == nil || *nested.ParentID != root.ID {
		t.Fatalf("nested parent = %v, want root %v", nested.ParentID, root.ID)
	}

	// детерминированный порядок ответов
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if _, err := database.Pool.Exec(context.Background(),
		`UPDATE comment.comments SET created_at = $2 WHERE id = $1`, reply.ID, base); err != nil {
		t.Fatalf("set reply created_at: %v", err)
	}
	if _, err := database.Pool.Exec(context.Background(),
		`UPDATE comment.comments SET created_at = $2 WHERE id = $1`, nested.ID, base.Add(time.Second)); err != nil {
		t.Fatalf("set nested created_at: %v", err)
	}

	// корни под постом (публично)
	w = serve(ListComments, newRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/posts/%s/comments", postID), "", postPath, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list roots: %d %s", w.Code, w.Body.String())
	}
	page := decodeComments(t, w)
	if len(page.Items) != 1 || page.Items[0].ID != root.ID {
		t.Fatalf("roots = %+v, want only root %v", page.Items, root.ID)
	}

	// ответы ветки в порядке возрастания
	w = serve(ListReplies, newRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/comments/%s/replies", root.ID), "",
		map[string]string{"commentId": root.ID.String()}, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list replies: %d %s", w.Code, w.Body.String())
	}
	page = decodeComments(t, w)
	if len(page.Items) != 2 || page.Items[0].ID != reply.ID || page.Items[1].ID != nested.ID {
		t.Fatalf("replies = %+v, want [%v %v]", page.Items, reply.ID, nested.ID)
	}
	if page.NextCursor != nil {
		t.Fatalf("next_cursor = %q on the last page, want nil", *page.NextCursor)
	}

	w = serve(ListReplies, newRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/comments/%s/replies?limit=2", root.ID), "",
		map[string]string{"commentId": root.ID.String()}, nil))
	page = decodeComments(t, w)
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Fatalf("exact-limit page: items=%d cursor=%v, want 2 items and nil cursor", len(page.Items), page.NextCursor)
	}

	// чужой не может редактировать и удалять
	w = serve(UpdateComment, newRequest(http.MethodPatch,
		fmt.Sprintf("/api/v1/comments/%s", root.ID), `{"text":"hacked"}`,
		map[string]string{"commentId": root.ID.String()}, &bobID))
	if w.Code != http.StatusForbidden {
		t.Fatalf("foreign update: %d %s", w.Code, w.Body.String())
	}
	w = serve(DeleteComment, newRequest(http.MethodDelete,
		fmt.Sprintf("/api/v1/comments/%s", reply.ID), "",
		map[string]string{"commentId": reply.ID.String()}, &aliceID))
	if w.Code != http.StatusForbidden {
		t.Fatalf("foreign delete: %d %s", w.Code, w.Body.String())
	}

	// редактирование автором
	w = serve(UpdateComment, newRequest(http.MethodPatch,
		fmt.Sprintf("/api/v1/comments/%s", root.ID), `{"text":"edited"}`,
		map[string]string{"commentId": root.ID.String()}, &aliceID))
	if w.Code != http.StatusOK {
		t.Fatalf("update root: %d %s", w.Code, w.Body.String())
	}
	if updated := decodeComment(t, w); updated.Text != "edited" {
		t.Fatalf("updated text = %q", updated.Text)
	}

	// удаление автором — мягкое, с заглушкой
	w = serve(DeleteComment, newRequest(http.MethodDelete,
		fmt.Sprintf("/api/v1/comments/%s", nested.ID), "",
		map[string]string{"commentId": nested.ID.String()}, &aliceID))
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete nested: %d %s", w.Code, w.Body.String())
	}
	w = serve(ListReplies, newRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/comments/%s/replies", root.ID), "",
		map[string]string{"commentId": root.ID.String()}, nil))
	page = decodeComments(t, w)
	if len(page.Items) != 2 || !page.Items[1].IsDeleted || page.Items[1].Text != "" {
		t.Fatalf("replies after delete = %+v", page.Items)
	}

	// лайки идемпотентны
	likePath := map[string]string{"commentId": reply.ID.String()}
	for i := 0; i < 2; i++ {
		w = serve(LikeComment, newRequest(http.MethodPut,
			fmt.Sprintf("/api/v1/comments/%s/like", reply.ID), "", likePath, &bobID))
		if w.Code != http.StatusNoContent {
			t.Fatalf("like #%d: %d %s", i+1, w.Code, w.Body.String())
		}
	}
	var likes int
	if err := database.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM comment.comment_likes WHERE comment_id = $1`, reply.ID).Scan(&likes); err != nil {
		t.Fatalf("count likes: %v", err)
	}
	if likes != 1 {
		t.Fatalf("likes after double like = %d, want 1", likes)
	}
	w = serve(ListReplies, newRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/comments/%s/replies", root.ID), "",
		map[string]string{"commentId": root.ID.String()}, &bobID))
	page = decodeComments(t, w)
	if len(page.Items) != 2 || page.Items[0].LikesCount != 1 || !page.Items[0].IsLiked {
		t.Fatalf("reply likes for bob = %+v, want count 1 and is_liked", page.Items)
	}
	w = serve(UnlikeComment, newRequest(http.MethodDelete,
		fmt.Sprintf("/api/v1/comments/%s/like", reply.ID), "", likePath, &bobID))
	if w.Code != http.StatusNoContent {
		t.Fatalf("unlike: %d %s", w.Code, w.Body.String())
	}
}

func TestHandlerCreateCommentPostErrors(t *testing.T) {
	needHandlersDB(t)
	aliceID, _ := newDBUser(t)
	bobID, _ := newDBUser(t)

	cases := []struct {
		name   string
		status string // статус поста; "" — поста нет
		want   int
	}{
		{"missing post", "", http.StatusNotFound},
		{"deleted post", "deleted", http.StatusNotFound},
		{"hidden post", "hidden", http.StatusNotFound},
		{"banned post", "banned", http.StatusNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			postID := uuid.New()
			if tc.status != "" {
				postID = newDBPost(t, aliceID, tc.status)
			}
			w := serve(CreateComment, newRequest(http.MethodPost,
				fmt.Sprintf("/api/v1/posts/%s/comments", postID), `{"text":"hello"}`,
				map[string]string{"postId": postID.String()}, &bobID))
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestHandlerCreateCommentForeignParent(t *testing.T) {
	needHandlersDB(t)
	aliceID, _ := newDBUser(t)
	bobID, _ := newDBUser(t)
	postID := newDBPost(t, aliceID, "active")
	otherPostID := newDBPost(t, aliceID, "active")

	w := serve(CreateComment, newRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/posts/%s/comments", postID), `{"text":"root"}`,
		map[string]string{"postId": postID.String()}, &aliceID))
	if w.Code != http.StatusCreated {
		t.Fatalf("create root: %d %s", w.Code, w.Body.String())
	}
	root := decodeComment(t, w)

	w = serve(CreateComment, newRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/posts/%s/comments", otherPostID),
		fmt.Sprintf(`{"text":"x","parent_id":%q}`, root.ID.String()),
		map[string]string{"postId": otherPostID.String()}, &bobID))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("foreign parent: %d, want 400 (%s)", w.Code, w.Body.String())
	}
}
