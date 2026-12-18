package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostStoreWithServiceRole(t *testing.T) {
	dsn := os.Getenv("POST_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("POST_TEST_DATABASE_URL points to a migrated, disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	id := uuid.New()
	name := "u" + id.String()[:8]
	if _, err := admin.Exec(ctx, "SELECT auth.register_user($1, $2, 'test', $2, NULL, NULL, NULL)", id, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		pool, err := pgxpool.New(cleanupCtx, dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer pool.Close()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM auth.users WHERE id = $1", id); err != nil {
			t.Error(err)
		}
	})

	roleConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	roleConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE microblog_post")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, roleConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := postStore{pool: pool}

	created, err := store.create(ctx, id, "Текстовый пост")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Author.ID != id || got.Author.Username != name || got.Text == nil || *got.Text != "Текстовый пост" {
		t.Fatalf("unexpected stored post: %+v", got)
	}
	if _, err := pool.Exec(ctx, "UPDATE post.posts SET status = 'hidden' WHERE id = $1", created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.get(ctx, created.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("hidden post returned: %v", err)
	}

	if _, err := admin.Exec(ctx, "UPDATE auth.users SET status = 'banned' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.create(ctx, id, "blocked"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("banned author could post: %v", err)
	}
}
