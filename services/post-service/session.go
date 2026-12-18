package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

var (
	errUnauthenticated = errors.New("authentication required")
	errForbidden       = errors.New("account is not active")
)

type sessionClient struct {
	url  string
	http *http.Client
}

func (s sessionClient) validate(ctx context.Context, authorization string) (uuid.UUID, error) {
	scheme, token, ok := strings.Cut(authorization, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return uuid.Nil, errUnauthenticated
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return uuid.Nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.http.Do(req)
	if err != nil {
		return uuid.Nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return uuid.Nil, errUnauthenticated
	case http.StatusForbidden:
		return uuid.Nil, errForbidden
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
