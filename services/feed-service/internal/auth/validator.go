package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrUnauthenticated = errors.New("authentication required")
	ErrForbidden       = errors.New("account is not active")
)

// Validator checks sessions through Auth Service's /internal/session endpoint.
type Validator struct {
	url  string
	http *http.Client
}

func NewValidator(authServiceURL string) (*Validator, error) {
	u, err := url.Parse(authServiceURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("AUTH_SERVICE_URL must be an HTTP(S) URL")
	}
	return &Validator{
		url: u.JoinPath("internal/session").String(),
		http: &http.Client{
			Timeout:       500 * time.Millisecond,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Validate sends the Authorization header to Auth Service and returns the
// authenticated user id. ErrUnauthenticated and ErrForbidden are domain errors;
// any other error means Auth Service is unavailable or returned an invalid reply.
func (v *Validator) Validate(ctx context.Context, authorization string) (uuid.UUID, error) {
	scheme, token, ok := strings.Cut(authorization, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return uuid.Nil, ErrUnauthenticated
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.url, nil)
	if err != nil {
		return uuid.Nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := v.http.Do(req)
	if err != nil {
		return uuid.Nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return uuid.Nil, ErrUnauthenticated
	case http.StatusForbidden:
		return uuid.Nil, ErrForbidden
	case http.StatusOK:
		var session struct {
			UserID uuid.UUID `json:"user_id"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&session); err != nil || session.UserID == uuid.Nil {
			return uuid.Nil, errors.New("invalid session response from Auth")
		}
		return session.UserID, nil
	default:
		return uuid.Nil, fmt.Errorf("Auth returned HTTP %d", resp.StatusCode)
	}
}
