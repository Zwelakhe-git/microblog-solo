package auth

import (
	"context"
	"testing"
	"time"

	"auth_service/internal/redisdb"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// setupRedis поднимает Redis в памяти и подменяет им глобальный клиент.
func setupRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr := miniredis.RunT(t)
	cli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	old := redisdb.RedisCli
	redisdb.RedisCli = cli
	t.Cleanup(func() {
		cli.Close()
		redisdb.RedisCli = old
	})
	return mr
}

func TestLogout_BlacklistsOnlyThatToken(t *testing.T) {
	setSecret(t)
	mr := setupRedis(t)
	ctx := context.Background()

	tokA, _, _ := CreateToken(uuid.New())
	tokB, _, _ := CreateToken(uuid.New())
	a, _ := VerifyToken(tokA)
	b, _ := VerifyToken(tokB)

	if out, err := LoggedOut(ctx, a.Jti); err != nil || out {
		t.Fatalf("до logout: LoggedOut = %v, %v; ожидали false, nil", out, err)
	}

	if err := InvalidateToken(ctx, tokA); err != nil {
		t.Fatalf("InvalidateToken: %v", err)
	}

	if out, err := LoggedOut(ctx, a.Jti); err != nil || !out {
		t.Fatalf("после logout: LoggedOut(A) = %v, %v; ожидали true, nil", out, err)
	}
	if out, _ := LoggedOut(ctx, b.Jti); out {
		t.Fatal("logout токена A заблокировал токен B")
	}

	// ключ в чёрном списке живёт не дольше самого токена
	ttl := mr.TTL(blackListTokenKeyPref + a.Jti.String())
	if ttl <= 0 || ttl > 24*time.Hour {
		t.Fatalf("TTL ключа чёрного списка = %v, ожидали (0, 24h]", ttl)
	}
}

func TestInvalidateToken_RejectsBadToken(t *testing.T) {
	setSecret(t)
	setupRedis(t)
	if err := InvalidateToken(context.Background(), "garbage"); err == nil {
		t.Fatal("ожидали ошибку для невалидного токена")
	}
}

func TestLoggedOut_RedisDown(t *testing.T) {
	setSecret(t)
	mr := setupRedis(t)
	mr.Close()
	if _, err := LoggedOut(context.Background(), uuid.New()); err == nil {
		t.Fatal("при недоступном Redis ожидали ошибку")
	}
}
