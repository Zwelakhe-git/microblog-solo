package limiter

import (
	"auth_service/internal/redisdb"
	"context"
	"time"
	"errors"
)

const (
	maxLoginAttempt = 5
	loginCounterKeyTTLMin = 15
	loginLockKeyPref = "login:lock:"
	loginFailKeyPref = "login:fail:"
)

var ErrRedisUnavailable = errors.New("Redis unavailable")
func AllowLogin(ctx context.Context, login string) (bool, time.Duration, error) {
	key := loginLockKeyPref + login
	exists, err := redisdb.RedisCli.Exists(ctx, key).Result()
	if err != nil {
		return false, 0, err
 	}
	if exists > 0 {
		ttl, err := redisdb.RedisCli.TTL(ctx, key).Result()
		if err != nil {
			return false, 0, err
		}
		return false, ttl, nil
	}
	
	return true, 0, nil
}

func IncreaseFailedLoginAttempts(ctx context.Context, login string) error {
	key := loginFailKeyPref + login
	val, err := redisdb.RedisCli.Incr(ctx, key).Result()
	if err != nil {
		return err
	}
	if val >= maxLoginAttempt {
		
		if err = redisdb.RedisCli.Del(ctx, key).Err(); err != nil { return err }
		lockKey := loginLockKeyPref + login
		
		if err = redisdb.RedisCli.Set(ctx, lockKey, 1, loginCounterKeyTTLMin*time.Minute).Err(); err != nil {
			return err
		}
	} else if val == 1 {
		if err := redisdb.RedisCli.Expire(ctx, key, loginCounterKeyTTLMin * time.Minute).Err(); err != nil {
			return err
		}
	}
	return nil
}

func ResetLoginLimitCounter(ctx context.Context, login string) error {
	key1 := loginLockKeyPref + login
	key2 := loginFailKeyPref + login
	for _, key := range []string{key1,key2}{
		if err := redisdb.RedisCli.Del(ctx, key).Err(); err != nil {
			return err
		}
	}
	return nil
}