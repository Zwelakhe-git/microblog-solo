package middleware

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"notification_service/internal/apperr"
	"notification_service/internal/httpx"
	"notification_service/internal/reqctx"

	"github.com/google/uuid"
)

// Auth проверяет токен через auth-service: GET {AUTH_SERVICE_URL}/internal/session.
// Так же устроено в profile-service и post-service.
type Auth struct {
	sessionURL string
	client     *http.Client
}

func NewAuth(baseURL string) (*Auth, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("AUTH_SERVICE_URL must be an HTTP(S) URL")
	}
	return &Auth{
		sessionURL: u.JoinPath("internal/session").String(),
		client: &http.Client{
			Timeout:       500 * time.Millisecond,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (a *Auth) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found || token == "" {
			httpx.WriteError(w, r, apperr.NotAuthorized("Authentication required"))
			return
		}

		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.sessionURL, nil)
		if err != nil {
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := a.client.Do(req)
		if err != nil {
			httpx.WriteError(w, r, apperr.Dependency("auth service unavailable", err))
			return
		}
		defer resp.Body.Close()

		switch resp.StatusCode {
		case http.StatusOK:
			var session struct {
				UserID uuid.UUID `json:"user_id"`
			}
			if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&session); err != nil || session.UserID == uuid.Nil {
				httpx.WriteError(w, r, apperr.Internal(errors.New("invalid session response from auth")))
				return
			}
			reqctx.SetUserID(r.Context(), session.UserID)
			next.ServeHTTP(w, r)
		case http.StatusUnauthorized:
			httpx.WriteError(w, r, apperr.NotAuthorized("Authentication required"))
		case http.StatusForbidden:
			httpx.WriteError(w, r, apperr.Forbidden("Account is not active"))
		case http.StatusServiceUnavailable:
			httpx.WriteError(w, r, apperr.Dependency("auth service unavailable", errors.New("auth returned 503")))
		default:
			httpx.WriteError(w, r, apperr.Internal(fmt.Errorf("auth returned HTTP %d", resp.StatusCode)))
		}
	})
}
