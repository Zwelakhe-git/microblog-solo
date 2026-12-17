// Package auth keeps the signed-in GitHub login in a cookie.
//
// The cookie is "login|expiry|signature", where the signature is an
// HMAC-SHA256 of the first two parts with SESSION_SECRET. Anyone can read
// the cookie, but nobody without the secret can forge or change it.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	SessionCookie = "portal_session"
	StateCookie   = "portal_oauth_state"
	SessionTTL    = 7 * 24 * time.Hour
)

var ErrNoSession = errors.New("not signed in")

type Sessions struct {
	Secret []byte
	Secure bool // set the Secure flag (only when the portal is served over https)
	Now    func() time.Time
}

func (s *Sessions) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Sessions) sign(payload string) string {
	m := hmac.New(sha256.New, s.Secret)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Set gives the browser a session cookie for login.
func (s *Sessions) Set(w http.ResponseWriter, login string) {
	exp := s.now().Add(SessionTTL)
	payload := login + "|" + strconv.FormatInt(exp.Unix(), 10)
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: payload + "|" + s.sign(payload), Path: "/",
		Expires: exp, HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
	})
}

// Login returns the signed-in login, or ErrNoSession.
func (s *Sessions) Login(r *http.Request) (string, error) {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return "", ErrNoSession
	}
	parts := strings.Split(c.Value, "|")
	if len(parts) != 3 {
		return "", ErrNoSession
	}
	payload := parts[0] + "|" + parts[1]
	if !hmac.Equal([]byte(parts[2]), []byte(s.sign(payload))) {
		return "", ErrNoSession
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || s.now().Unix() > exp || parts[0] == "" {
		return "", ErrNoSession
	}
	return parts[0], nil
}

func (s *Sessions) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

// NewState makes the random "state" value that ties the GitHub callback to
// this browser (protects the login from CSRF), and stores it in a cookie.
func (s *Sessions) NewState(w http.ResponseWriter) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	st := base64.RawURLEncoding.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{
		Name: StateCookie, Value: st, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode,
	})
	return st
}

// CheckState compares the callback's state with the cookie and deletes the cookie.
func (s *Sessions) CheckState(w http.ResponseWriter, r *http.Request) bool {
	c, err := r.Cookie(StateCookie)
	http.SetCookie(w, &http.Cookie{Name: StateCookie, Value: "", Path: "/", MaxAge: -1})
	got := r.URL.Query().Get("state")
	return err == nil && got != "" && hmac.Equal([]byte(c.Value), []byte(got))
}
