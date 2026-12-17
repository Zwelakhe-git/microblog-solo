package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func cookieRequest(rec *httptest.ResponseRecorder, name string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			r.AddCookie(c)
		}
	}
	return r
}

func TestSessionRoundTrip(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := &Sessions{Secret: []byte("0123456789abcdef"), Now: func() time.Time { return now }}
	rec := httptest.NewRecorder()
	s.Set(rec, "zwelakhe")
	r := cookieRequest(rec, SessionCookie)

	if login, err := s.Login(r); err != nil || login != "zwelakhe" {
		t.Fatalf("%q %v", login, err)
	}

	// expired
	now = now.Add(SessionTTL + time.Second)
	if _, err := s.Login(r); err != ErrNoSession {
		t.Fatal("expired session accepted")
	}
}

func TestForgedCookie(t *testing.T) {
	s := &Sessions{Secret: []byte("0123456789abcdef")}
	rec := httptest.NewRecorder()
	s.Set(rec, "alice")
	c := rec.Result().Cookies()[0]
	c.Value = strings.Replace(c.Value, "alice", "admin", 1)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(c)
	if _, err := s.Login(r); err == nil {
		t.Fatal("changed login must not verify")
	}

	other := &Sessions{Secret: []byte("another-secret-xx")}
	if _, err := other.Login(cookieRequest(rec, SessionCookie)); err == nil {
		t.Fatal("cookie signed with another secret accepted")
	}
	if _, err := s.Login(httptest.NewRequest(http.MethodGet, "/", nil)); err != ErrNoSession {
		t.Fatal("no cookie")
	}
}

func TestState(t *testing.T) {
	s := &Sessions{Secret: []byte("x")}
	rec := httptest.NewRecorder()
	st := s.NewState(rec)

	r := cookieRequest(rec, StateCookie)
	r.URL.RawQuery = "state=" + st
	if !s.CheckState(httptest.NewRecorder(), r) {
		t.Fatal("matching state rejected")
	}
	r2 := cookieRequest(rec, StateCookie)
	r2.URL.RawQuery = "state=other"
	if s.CheckState(httptest.NewRecorder(), r2) {
		t.Fatal("wrong state accepted")
	}
	r3 := httptest.NewRequest(http.MethodGet, "/?state="+st, nil)
	if s.CheckState(httptest.NewRecorder(), r3) {
		t.Fatal("state without cookie accepted")
	}
}
