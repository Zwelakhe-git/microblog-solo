package redisdb

import (
	"context"
	"fmt"
	"github.com/redis/go-redis/v9"
	"os"
	"profile_service/internal/apperr"
	"profile_service/internal/reqctx"
)

var RedisCli *redis.Client

func Connect(ctx context.Context) error {
	host := os.Getenv("REDIS_HOST")
	port := os.Getenv("REDIS_PORT")
	dsn := fmt.Sprintf("%s:%s", host, port)
	pass := os.Getenv("REDIS_PASSWORD")

	RedisCli = redis.NewClient(&redis.Options{
		Addr:     dsn,
		Password: pass,
		DB:       0,
	})
	if err := RedisCli.Ping(ctx).Err(); err != nil {
		reqctx.SetError(ctx, err)
		RedisCli.Close()
		return apperr.Dependency("Redis not available: " + err.Error())
	}
	return nil
}
