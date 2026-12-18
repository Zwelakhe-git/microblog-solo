package config

import (
	"strings"
	"testing"
)

func setAll(t *testing.T) {
	for k, v := range map[string]string{
		"APP_PORT": "", "PORT": "", "NOTIFICATION_QUEUE": "",
		"AUTH_SERVICE_URL": "http://auth:8081", "POSTGRES_HOST": "pg",
		"RABBITMQ_HOST": "mq", "RABBITMQ_EXCHANGE": "microblog.events",
	} {
		t.Setenv(k, v)
	}
}

func TestLoad_Defaults(t *testing.T) {
	setAll(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "8088" || c.Queue != "notification.q" || c.AuthURL != "http://auth:8081" {
		t.Errorf("config = %+v", c)
	}
}

func TestLoad_PortFromCluster(t *testing.T) {
	setAll(t)
	t.Setenv("PORT", "8080")
	if c, _ := Load(); c.Port != "8080" {
		t.Errorf("Port = %s", c.Port)
	}
	t.Setenv("APP_PORT", "9999")
	if c, _ := Load(); c.Port != "9999" {
		t.Errorf("APP_PORT должен быть важнее PORT, получили %s", c.Port)
	}
}

func TestLoad_Missing(t *testing.T) {
	setAll(t)
	t.Setenv("RABBITMQ_EXCHANGE", "")
	t.Setenv("AUTH_SERVICE_URL", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "RABBITMQ_EXCHANGE") || !strings.Contains(err.Error(), "AUTH_SERVICE_URL") {
		t.Fatalf("ошибка = %v", err)
	}
}
