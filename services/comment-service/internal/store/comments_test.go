package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"comment_service/internal/database"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

// Интеграционные тесты: работают с настоящим PostgreSQL из переменных
// POSTGRES_*. Если базы нет или POSTGRES_HOST указывает на кластер — SKIP.

var dbReady bool

func TestMain(m *testing.M) {
	_ = godotenv.Load("../../.env")

	if strings.Contains(os.Getenv("POSTGRES_HOST"), "svc.cluster.local") {
		os.Stderr.WriteString("store tests: POSTGRES_HOST points to cluster, integration tests skipped\n")
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := database.Connect(ctx); err == nil {
			dbReady = true
		} else {
			os.Stderr.WriteString("store tests: PostgreSQL unavailable, skipped: " + err.Error() + "\n")
		}
		cancel()
	}

	code := m.Run()
	database.Close()
	os.Exit(code)
}

func needDB(t *testing.T) context.Context {
	t.Helper()
	if !dbReady {
		t.Skip("PostgreSQL недоступен")
	}
	return context.Background()
}

type testUser struct {
	id       uuid.UUID
	username string
}

func newTestUser(t *testing.T) testUser {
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
	return testUser{id: id, username: username}
}

func newTestPost(t *testing.T, author uuid.UUID, status string) uuid.UUID {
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

func setCreatedAt(t *testing.T, commentID uuid.UUID, at time.Time) {
	t.Helper()
	_, err := database.Pool.Exec(context.Background(),
		`UPDATE comment.comments SET created_at = $2 WHERE id = $1`, commentID, at)
	if err != nil {
		t.Fatalf("set created_at: %v", err)
	}
}

func uuidPtr(id uuid.UUID) *uuid.UUID { return &id }

func TestCreateCommentThread(t *testing.T) {
	ctx := needDB(t)
	alice := newTestUser(t)
	bob := newTestUser(t)
	postID := newTestPost(t, alice.id, "active")

	root, err := CreateComment(ctx, postID, alice.id, "root", nil, nil)
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	if root.ParentID != nil {
		t.Fatalf("root parent_id = %v, want nil", root.ParentID)
	}
	if root.AuthorName != alice.username {
		t.Fatalf("root author = %q, want %q", root.AuthorName, alice.username)
	}

	reply, err := CreateComment(ctx, postID, bob.id, "reply", &root.ID, &alice.id)
	if err != nil {
		t.Fatalf("create reply: %v", err)
	}
	if reply.ParentID == nil || *reply.ParentID != root.ID {
		t.Fatalf("reply parent_id = %v, want %v", reply.ParentID, root.ID)
	}
	if reply.ReplyToUserID == nil || *reply.ReplyToUserID != alice.id {
		t.Fatalf("reply reply_to_user_id = %v, want %v", reply.ReplyToUserID, alice.id)
	}

	nested, err := CreateComment(ctx, postID, alice.id, "nested", &reply.ID, &bob.id)
	if err != nil {
		t.Fatalf("create nested reply: %v", err)
	}
	if nested.ParentID == nil || *nested.ParentID != root.ID {
		t.Fatalf("nested reply parent_id = %v, want %v (root)", nested.ParentID, root.ID)
	}
	if nested.ReplyToUserID == nil || *nested.ReplyToUserID != bob.id {
		t.Fatalf("nested reply reply_to_user_id = %v, want %v", nested.ReplyToUserID, bob.id)
	}
}

func TestCreateCommentParentErrors(t *testing.T) {
	ctx := needDB(t)
	alice := newTestUser(t)
	bob := newTestUser(t)
	postID := newTestPost(t, alice.id, "active")
	otherPostID := newTestPost(t, alice.id, "active")

	root, err := CreateComment(ctx, postID, alice.id, "root", nil, nil)
	if err != nil {
		t.Fatalf("create root: %v", err)
	}

	if _, err := CreateComment(ctx, otherPostID, bob.id, "x", &root.ID, nil); !errors.Is(err, ErrParentMismatch) {
		t.Fatalf("foreign parent: got %v, want ErrParentMismatch", err)
	}
	if _, err := CreateComment(ctx, postID, bob.id, "x", uuidPtr(uuid.New()), nil); !errors.Is(err, ErrParentNotFound) {
		t.Fatalf("missing parent: got %v, want ErrParentNotFound", err)
	}
	if _, err := CreateComment(ctx, postID, bob.id, "x", nil, uuidPtr(uuid.New())); !errors.Is(err, ErrBadReference) {
		t.Fatalf("missing mentioned user: got %v, want ErrBadReference", err)
	}
	if err := DeleteComment(ctx, root.ID); err != nil {
		t.Fatalf("delete root: %v", err)
	}
	if _, err := CreateComment(ctx, postID, bob.id, "x", &root.ID, nil); !errors.Is(err, ErrParentDeleted) {
		t.Fatalf("reply to deleted parent: got %v, want ErrParentDeleted", err)
	}
}

func TestListCommentsOrderAndCursor(t *testing.T) {
	ctx := needDB(t)
	alice := newTestUser(t)
	bob := newTestUser(t)
	postID := newTestPost(t, alice.id, "active")

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	roots := make([]CommentRow, 0, 3)
	for i := 0; i < 3; i++ {
		c, err := CreateComment(ctx, postID, alice.id, fmt.Sprintf("root-%d", i), nil, nil)
		if err != nil {
			t.Fatalf("create root %d: %v", i, err)
		}
		at := base.Add(time.Duration(i) * time.Minute)
		setCreatedAt(t, c.ID, at)
		c.CreatedAt = at
		roots = append(roots, c)
	}

	page1, err := ListComments(ctx, postID, nil, 2, nil)
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if len(page1) != 2 || page1[0].ID != roots[2].ID || page1[1].ID != roots[1].ID {
		t.Fatalf("page 1: got %v, want [%v %v]", page1, roots[2].ID, roots[1].ID)
	}

	cursor := Cursor{CreatedAt: page1[1].CreatedAt, ID: page1[1].ID}
	page2, err := ListComments(ctx, postID, nil, 2, &cursor)
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(page2) != 1 || page2[0].ID != roots[0].ID {
		t.Fatalf("page 2: got %v, want [%v]", page2, roots[0].ID)
	}

	replies := make([]CommentRow, 0, 3)
	for i := 0; i < 3; i++ {
		c, err := CreateComment(ctx, postID, bob.id, fmt.Sprintf("reply-%d", i), &roots[0].ID, &alice.id)
		if err != nil {
			t.Fatalf("create reply %d: %v", i, err)
		}
		at := base.Add(time.Duration(i) * time.Second)
		setCreatedAt(t, c.ID, at)
		c.CreatedAt = at
		replies = append(replies, c)
	}

	got, err := ListComments(ctx, postID, &roots[0].ID, 10, nil)
	if err != nil {
		t.Fatalf("list replies: %v", err)
	}
	if len(got) != 3 || got[0].ID != replies[0].ID || got[1].ID != replies[1].ID || got[2].ID != replies[2].ID {
		t.Fatalf("replies order: got %v, want asc %v %v %v", got, replies[0].ID, replies[1].ID, replies[2].ID)
	}
}

func TestUpdateAndSoftDeleteComment(t *testing.T) {
	ctx := needDB(t)
	alice := newTestUser(t)
	bob := newTestUser(t)
	postID := newTestPost(t, alice.id, "active")

	root, err := CreateComment(ctx, postID, alice.id, "root", nil, nil)
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	reply, err := CreateComment(ctx, postID, bob.id, "reply", &root.ID, &alice.id)
	if err != nil {
		t.Fatalf("create reply: %v", err)
	}

	updated, err := UpdateComment(ctx, root.ID, "edited")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Text != "edited" || updated.UpdatedAt == nil {
		t.Fatalf("updated = %+v, want text edited and updated_at set", updated)
	}

	if err := DeleteComment(ctx, root.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	deleted, err := GetComment(ctx, root.ID)
	if err != nil {
		t.Fatalf("get deleted: %v", err)
	}
	if deleted.Status != "deleted" || deleted.Text != "" {
		t.Fatalf("deleted comment = status %q text %q", deleted.Status, deleted.Text)
	}

	// Ветка сохраняется: ответ всё ещё привязан к удалённому корню.
	stillThere, err := GetComment(ctx, reply.ID)
	if err != nil {
		t.Fatalf("get reply: %v", err)
	}
	if stillThere.Status != "active" || stillThere.ParentID == nil || *stillThere.ParentID != root.ID {
		t.Fatalf("reply after root delete = %+v", stillThere)
	}

	if _, err := UpdateComment(ctx, root.ID, "again"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update deleted: got %v, want ErrNotFound", err)
	}
	if err := DeleteComment(ctx, root.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete deleted: got %v, want ErrNotFound", err)
	}
}

func TestLikeCommentIdempotent(t *testing.T) {
	ctx := needDB(t)
	alice := newTestUser(t)
	postID := newTestPost(t, alice.id, "active")

	root, err := CreateComment(ctx, postID, alice.id, "root", nil, nil)
	if err != nil {
		t.Fatalf("create root: %v", err)
	}

	likes := func() int {
		var count int
		if err := database.Pool.QueryRow(ctx,
			`SELECT count(*) FROM comment.comment_likes WHERE comment_id = $1`, root.ID).Scan(&count); err != nil {
			t.Fatalf("count likes: %v", err)
		}
		return count
	}

	if err := LikeComment(ctx, alice.id, root.ID); err != nil {
		t.Fatalf("like: %v", err)
	}
	if err := LikeComment(ctx, alice.id, root.ID); err != nil {
		t.Fatalf("second like: %v", err)
	}
	if n := likes(); n != 1 {
		t.Fatalf("likes after double like = %d, want 1", n)
	}
	liked, err := LikedBy(ctx, alice.id, []uuid.UUID{root.ID})
	if err != nil {
		t.Fatalf("liked by: %v", err)
	}
	if !liked[root.ID] {
		t.Fatalf("liked map = %v, want root marked as liked", liked)
	}
	withCount, err := GetComment(ctx, root.ID)
	if err != nil {
		t.Fatalf("get liked comment: %v", err)
	}
	if withCount.LikesCount != 1 {
		t.Fatalf("likes count = %d, want 1", withCount.LikesCount)
	}

	if err := UnlikeComment(ctx, alice.id, root.ID); err != nil {
		t.Fatalf("unlike: %v", err)
	}
	if n := likes(); n != 0 {
		t.Fatalf("likes after unlike = %d, want 0", n)
	}

	if err := LikeComment(ctx, alice.id, uuid.New()); !errors.Is(err, ErrBadReference) {
		t.Fatalf("like missing comment: got %v, want ErrBadReference", err)
	}
}
