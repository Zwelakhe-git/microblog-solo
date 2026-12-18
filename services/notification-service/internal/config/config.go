// Package config читает настройки из переменных окружения.
package config

import (
	"errors"
	"os"
	"strings"
)

type Config struct {
	Port    string
	AuthURL string
	Queue   string // очередь RabbitMQ этого сервиса
}

// env возвращает первую непустую переменную из keys, иначе fallback.
// Локальный .env и ConfigMap кластера называют порт по-разному (APP_PORT / PORT).
func env(fallback string, keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return fallback
}

// Load читает конфигурацию. Подключения к Postgres и RabbitMQ читают свои
// переменные сами (POSTGRES_*, RABBITMQ_*), здесь проверяется только их наличие.
func Load() (Config, error) {
	c := Config{
		Port:    env("8088", "APP_PORT", "PORT"),
		AuthURL: env("", "AUTH_SERVICE_URL"),
		Queue:   env("notification.q", "NOTIFICATION_QUEUE"),
	}
	var missing []string
	for _, key := range []string{"AUTH_SERVICE_URL", "POSTGRES_HOST", "RABBITMQ_HOST", "RABBITMQ_EXCHANGE"} {
		if env("", key) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return Config{}, errors.New("missing required env: " + strings.Join(missing, ", "))
	}
	return c, nil
}
