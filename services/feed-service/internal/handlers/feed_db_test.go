package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"feed_service/internal/schemas"
	"feed_service/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestFollowingWithServiceRole runs against a migrated, disposable PostgreSQL
// database: FEED_TEST_DATABASE_URL=postgres://... go test ./...
func TestFollowingWithServiceRole(t *testing.T) {
	dsn := os.Getenv("FEED_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("FEED_TEST_DATABASE_URL points to a migrated, disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	viewer, followed, stranger, banned := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{viewer, followed, stranger, banned} {
		name := "u" + id.String()[:8]
		exec("SELECT auth.register_user($1, $2, 'test', $2, NULL, NULL, NULL)", id, name)
	}
	exec("INSERT INTO profile.subscriptions (follower_id, following_id) VALUES ($1, $2), ($1, $3)", viewer, followed, banned)

	newer := uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000003")
	tied := uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000002")
	older := uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000001")
	exec(`
		INSERT INTO post.posts (id, author_id, text, status, created_at) VALUES
		    ($1, $4, 'newer id', 'active', '2026-01-02 12:00:00.123456+00'),
		    ($2, $4, 'lower id', 'active', '2026-01-02 12:00:00.123456+00'),
		    ($3, $4, 'older time', 'active', '2026-01-01 12:00:00+00'),
		    (gen_random_uuid(), $4, 'hidden', 'hidden', '2026-01-03 12:00:00+00'),
		    (gen_random_uuid(), $4, 'deleted', 'deleted', '2026-01-03 12:00:00+00'),
		    (gen_random_uuid(), $5, 'stranger', 'active', '2026-01-03 12:00:00+00'),
		    (gen_random_uuid(), $6, 'banned author', 'active', '2026-01-03 12:00:00+00')
	`, newer, tied, older, followed, stranger, banned)
	// Ban after the post exists: guard_posts_banned blocks inserts by banned users.
	exec("UPDATE auth.users SET status = 'banned' WHERE id = $1", banned)
	exec("SET LOCAL ROLE microblog_feed")

	h := &Feed{Store: store.NewFeed(tx)}
	read := func(query string, me uuid.UUID) schemas.PostPage {
		t.Helper()
		rec := httptest.NewRecorder()
		if err := h.Following(rec, newRequest(query, &me)); err != nil {
			t.Fatalf("Following: %v", err)
		}
		var page schemas.PostPage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}

	query := "?limit=1"
	for i, id := range []uuid.UUID{newer, tied, older} {
		page := read(query, viewer)
		if len(page.Items) != 1 || page.Items[0].ID != id || page.Items[0].Author.ID != followed {
			t.Fatalf("page %d: expected post %s by %s, got %+v", i+1, id, followed, page)
		}
		if i == 2 {
			if page.NextCursor != nil {
				t.Fatal("last page returned a cursor")
			}
			break
		}
		if page.NextCursor == nil {
			t.Fatal("missing cursor")
		}
		query = "?limit=1&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	if page := read("", stranger); page.Items == nil || len(page.Items) != 0 || page.NextCursor != nil {
		t.Fatalf("expected an empty feed, got %+v", page)
	}
}
