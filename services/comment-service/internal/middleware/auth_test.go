package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"comment_service/internal/auth"
	"comment_service/internal/reqctx"

	"github.com/google/uuid"
)

func TestAuthenticate(t *testing.T) {
	userID := uuid.New()
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer valid":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"user_id": userID.String()})
		case "Bearer forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "Bearer broken":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(authSrv.Close)

	validator, err := auth.NewValidator(authSrv.URL)
	if err != nil {
		t.Fatalf("NewValidator: %v", err)
	}

	cases := []struct {
		name          string
		authorization string
		required      bool
		wantStatus    int
		wantCalled    bool
		wantUser      bool
	}{
		{"required missing", "", true, http.StatusUnauthorized, false, false},
		{"optional missing", "", false, http.StatusNoContent, true, false},
		{"required valid", "Bearer valid", true, http.StatusNoContent, true, true},
		{"optional valid", "Bearer valid", false, http.StatusNoContent, true, true},
		{"required invalid", "Bearer nope", true, http.StatusUnauthorized, false, false},
		{"optional invalid", "Bearer nope", false, http.StatusUnauthorized, false, false},
		{"required forbidden", "Bearer forbidden", true, http.StatusForbidden, false, false},
		{"required auth down", "Bearer broken", true, http.StatusServiceUnavailable, false, false},
		{"malformed scheme", "Basic valid", false, http.StatusUnauthorized, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			var gotUser *uuid.UUID
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				gotUser = reqctx.UserId(r.Context())
				w.WriteHeader(http.StatusNoContent)
			})
			var wrapped http.Handler
			if tc.required {
				wrapped = RequireAuth(validator, next)
			} else {
				wrapped = OptionalAuth(validator, next)
			}

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.authorization != "" {
				req.Header.Set("Authorization", tc.authorization)
			}
			ctx, _ := reqctx.New(req.Context())
			req = req.WithContext(ctx)
			rec := httptest.NewRecorder()
			wrapped.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if called != tc.wantCalled {
				t.Fatalf("handler called = %v, want %v", called, tc.wantCalled)
			}
			if tc.wantUser {
				if gotUser == nil || *gotUser != userID {
					t.Fatalf("user id = %v, want %v", gotUser, userID)
				}
			} else if gotUser != nil {
				t.Fatalf("user id = %v, want nil", *gotUser)
			}
		})
	}
}
