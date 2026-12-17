package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestValidatorValidate(t *testing.T) {
	userID := uuid.New()
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"user_id": userID.String()})
	}))
	t.Cleanup(srv.Close)

	validator, err := NewValidator(srv.URL)
	if err != nil {
		t.Fatalf("NewValidator: %v", err)
	}
	id, err := validator.Validate(context.Background(), "Bearer token-1")
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if id != userID {
		t.Fatalf("user id = %v, want %v", id, userID)
	}
	if gotPath != "/internal/session" {
		t.Fatalf("path = %q, want /internal/session", gotPath)
	}
	if gotAuth != "Bearer token-1" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

func TestValidatorDomainErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   error
	}{
		{"unauthorized", http.StatusUnauthorized, ErrUnauthenticated},
		{"forbidden", http.StatusForbidden, ErrForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			t.Cleanup(srv.Close)

			validator, err := NewValidator(srv.URL)
			if err != nil {
				t.Fatalf("NewValidator: %v", err)
			}
			if _, err := validator.Validate(context.Background(), "Bearer token"); !errors.Is(err, tc.want) {
				t.Fatalf("Validate error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidatorUnavailableAndBadBody(t *testing.T) {
	t.Run("server error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		t.Cleanup(srv.Close)
		validator, err := NewValidator(srv.URL)
		if err != nil {
			t.Fatalf("NewValidator: %v", err)
		}
		if _, err := validator.Validate(context.Background(), "Bearer token"); err == nil {
			t.Fatal("Validate returned nil error for HTTP 500")
		}
	})

	t.Run("bad response body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"user_id":"00000000-0000-0000-0000-000000000000"}`))
		}))
		t.Cleanup(srv.Close)
		validator, err := NewValidator(srv.URL)
		if err != nil {
			t.Fatalf("NewValidator: %v", err)
		}
		if _, err := validator.Validate(context.Background(), "Bearer token"); err == nil {
			t.Fatal("Validate returned nil error for empty user_id")
		}
	})
}

func TestValidatorRejectsMalformedAuthorization(t *testing.T) {
	validator, err := NewValidator("http://127.0.0.1:1")
	if err != nil {
		t.Fatalf("NewValidator: %v", err)
	}
	for _, header := range []string{"", "Bearer", "Basic abc", "Bearer a b"} {
		if _, err := validator.Validate(context.Background(), header); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("Validate(%q) error = %v, want ErrUnauthenticated", header, err)
		}
	}
}

func TestNewValidatorRejectsBadURL(t *testing.T) {
	for _, raw := range []string{"", "ftp://auth", "http://"} {
		if _, err := NewValidator(raw); err == nil {
			t.Fatalf("NewValidator(%q) returned nil error", raw)
		}
	}
}
