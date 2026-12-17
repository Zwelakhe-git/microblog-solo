package api

import (
	"net/http"
	"slices"
	"strings"
)

func (s *Server) redirectURI() string { return s.Cfg.PublicURL + "/api/v1/auth/callback" }

// login sends the browser to GitHub. Without OAuth configured there is nothing
// to sign in to, so it goes straight back to the app.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.OAuthEnabled() {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	state := s.Sessions.NewState(w)
	http.Redirect(w, r, s.OAuth.AuthorizeURL(s.Cfg.OAuthClientID, s.redirectURI(), state), http.StatusFound)
}

// callback is where GitHub sends the browser back with ?code=...&state=...
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.OAuthEnabled() {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if !s.Sessions.CheckState(w, r) {
		writeError(w, http.StatusBadRequest, "login expired or was started in another browser, try again")
		return
	}
	login, err := s.OAuth.Exchange(r.Context(), s.Cfg.OAuthClientID, s.Cfg.OAuthClientSecret,
		r.URL.Query().Get("code"), s.redirectURI())
	if err != nil {
		writeError(w, http.StatusBadGateway, "GitHub login failed: "+err.Error())
		return
	}
	if len(s.Cfg.AllowedUsers) > 0 && !slices.Contains(s.Cfg.AllowedUsers, strings.ToLower(login)) {
		writeError(w, http.StatusForbidden, login+" is not allowed to use this portal")
		return
	}
	s.Sessions.Set(w, login)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.Sessions.Clear(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"login": userFrom(r), "auth_enabled": s.Cfg.OAuthEnabled()})
}
