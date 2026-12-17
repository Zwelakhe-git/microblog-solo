package limiter

import (
	"context"
	"testing"
	"time"

	"auth_service/internal/redisdb"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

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

func fail(t *testing.T, login string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if err := IncreaseFailedLoginAttempts(context.Background(), login); err != nil {
			t.Fatalf("IncreaseFailedLoginAttempts #%d: %v", i+1, err)
		}
	}
}

func mustAllow(t *testing.T, login string, want bool) time.Duration {
	t.Helper()
	ok, ttl, err := AllowLogin(context.Background(), login)
	if err != nil {
		t.Fatalf("AllowLogin: %v", err)
	}
	if ok != want {
		t.Fatalf("AllowLogin = %v, ожидали %v", ok, want)
	}
	return ttl
}

func TestAllowLogin_NewLogin(t *testing.T) {
	setupRedis(t)
	mustAllow(t, "alice", true)
}

func TestLockAfterMaxFailures(t *testing.T) {
	setupRedis(t)

	fail(t, "alice", maxLoginAttempt-1)
	mustAllow(t, "alice", true) // 4 неудачи — ещё можно

	fail(t, "alice", 1)
	ttl := mustAllow(t, "alice", false) // 5-я неудача — блок

	if ttl <= 14*time.Minute || ttl > 15*time.Minute {
		t.Fatalf("Retry-After = %v, ожидали около 15 минут", ttl)
	}
}

func TestLockExpiresAfter15Minutes(t *testing.T) {
	mr := setupRedis(t)

	fail(t, "alice", maxLoginAttempt)
	mustAllow(t, "alice", false)

	mr.FastForward(15*time.Minute + time.Second)
	mustAllow(t, "alice", true)
}

func TestFurtherFailuresDoNotExtendLock(t *testing.T) {
	mr := setupRedis(t)

	fail(t, "alice", maxLoginAttempt)
	mr.FastForward(10 * time.Minute)
	fail(t, "alice", 3) // пока заблокирован, пробует ещё

	mr.FastForward(5*time.Minute + time.Second)
	mustAllow(t, "alice", true)
}

func TestResetClearsCounter(t *testing.T) {
	setupRedis(t)
	ctx := context.Background()

	fail(t, "alice", maxLoginAttempt-1)
	if err := ResetLoginLimitCounter(ctx, "alice"); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	fail(t, "alice", maxLoginAttempt-1)
	mustAllow(t, "alice", true) // счётчик начался заново
}

func TestLoginsAreIndependent(t *testing.T) {
	setupRedis(t)
	fail(t, "alice", maxLoginAttempt)
	mustAllow(t, "alice", false)
	mustAllow(t, "bob", true)
}

func TestRedisDown(t *testing.T) {
	mr := setupRedis(t)
	mr.Close()
	if _, _, err := AllowLogin(context.Background(), "alice"); err == nil {
		t.Fatal("при недоступном Redis ожидали ошибку (→ 503)")
	}
}
