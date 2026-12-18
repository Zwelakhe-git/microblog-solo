// Package config читает настройки из переменных окружения.
package config

import (
	"errors"
	"net"
	"os"
	"strings"
)

type Config struct {
	Port      string
	AuthURL   string
	PublicURL string

	MinioEndpoint string
	MinioUser     string
	MinioPassword string
	MinioBucket   string
	MinioSSL      bool
}

// env возвращает первую непустую переменную из keys, иначе fallback.
// Несколько имён нужны, потому что локальный .env и общий ConfigMap кластера
// (microblog-config) называют одно и то же по-разному.
func env(fallback string, keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return fallback
}

func Load() (Config, error) {
	c := Config{
		// в чарте кластера порт передаётся как PORT, локально — APP_PORT
		Port:          env("8086", "APP_PORT", "PORT"),
		AuthURL:       env("", "AUTH_SERVICE_URL"),
		PublicURL:     strings.TrimSuffix(env("/api/v1/media", "MEDIA_PUBLIC_URL"), "/"),
		MinioEndpoint: net.JoinHostPort(env("", "MINIO_HOST"), env("9000", "MINIO_PORT")),
		MinioUser:     env("", "MINIO_ROOT_USER", "MINIO_ACCESS_KEY"),
		MinioPassword: env("", "MINIO_ROOT_PASSWORD", "MINIO_SECRET_KEY"),
		// в кластере бакеты разделены: MINIO_BUCKET_MEDIA, _AVATARS, _TEMP; берём бакет медиа
		MinioBucket: env("", "MINIO_BUCKET", "MINIO_BUCKET_MEDIA"),
		MinioSSL:    env("false", "MINIO_USE_SSL") == "true",
	}

	var missing []string
	for name, v := range map[string]string{
		"AUTH_SERVICE_URL": c.AuthURL,
		"MINIO_HOST":       env("", "MINIO_HOST"),
		"MINIO_ROOT_USER (или MINIO_ACCESS_KEY)":     c.MinioUser,
		"MINIO_ROOT_PASSWORD (или MINIO_SECRET_KEY)": c.MinioPassword,
		"MINIO_BUCKET (или MINIO_BUCKET_MEDIA)":      c.MinioBucket,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return Config{}, errors.New("missing required env: " + strings.Join(missing, ", "))
	}
	return c, nil
}
