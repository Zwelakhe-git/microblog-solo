package config

import (
	"strings"
	"testing"
)

// clearAll убирает переменные, которые могут прийти из окружения, где запускают тесты.
func clearAll(t *testing.T) {
	for _, k := range []string{"APP_PORT", "PORT", "MINIO_PORT", "MEDIA_PUBLIC_URL", "MINIO_USE_SSL",
		"MINIO_BUCKET", "MINIO_BUCKET_MEDIA", "MINIO_ROOT_USER", "MINIO_ACCESS_KEY",
		"MINIO_ROOT_PASSWORD", "MINIO_SECRET_KEY", "AUTH_SERVICE_URL", "MINIO_HOST"} {
		t.Setenv(k, "")
	}
}

func setRequired(t *testing.T) {
	clearAll(t)
	t.Setenv("AUTH_SERVICE_URL", "http://auth:8082")
	t.Setenv("MINIO_HOST", "minio")
	t.Setenv("MINIO_ROOT_USER", "u")
	t.Setenv("MINIO_ROOT_PASSWORD", "p")
	t.Setenv("MINIO_BUCKET", "b")
}

func TestLoad_Defaults(t *testing.T) {
	setRequired(t)

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8086" || c.MinioEndpoint != "minio:9000" || c.PublicURL != "/api/v1/media" || c.MinioSSL {
		t.Errorf("config = %+v", c)
	}
}

func TestLoad_ClusterNames(t *testing.T) {
	// так переменные называются в чарте и ConfigMap microblog-config
	clearAll(t)
	t.Setenv("AUTH_SERVICE_URL", "http://auth:8082")
	t.Setenv("MINIO_HOST", "minio")
	t.Setenv("PORT", "8080")
	t.Setenv("MINIO_BUCKET_MEDIA", "media")
	t.Setenv("MINIO_ACCESS_KEY", "u")
	t.Setenv("MINIO_SECRET_KEY", "p")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8080" || c.MinioBucket != "media" || c.MinioUser != "u" || c.MinioPassword != "p" {
		t.Errorf("config = %+v", c)
	}
}

func TestLoad_AppPortWinsOverPort(t *testing.T) {
	setRequired(t)
	t.Setenv("APP_PORT", "8086")
	t.Setenv("PORT", "8080")
	if c, _ := Load(); c.Port != "8086" {
		t.Errorf("Port = %s, ожидали APP_PORT", c.Port)
	}
}

func TestLoad_TrimsPublicURLSlash(t *testing.T) {
	setRequired(t)
	t.Setenv("MEDIA_PUBLIC_URL", "https://example.com/api/v1/media/")
	c, _ := Load()
	if c.PublicURL != "https://example.com/api/v1/media" {
		t.Errorf("PublicURL = %q", c.PublicURL)
	}
}

func TestLoad_MissingRequired(t *testing.T) {
	setRequired(t)
	t.Setenv("MINIO_BUCKET", "")
	t.Setenv("AUTH_SERVICE_URL", "")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "MINIO_BUCKET") || !strings.Contains(err.Error(), "AUTH_SERVICE_URL") {
		t.Fatalf("ошибка должна перечислять пропущенные переменные: %v", err)
	}
}
