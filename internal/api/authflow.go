package api

import (
	"net/http"
	"strings"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/session"
)

// identify resolves the calling user, preferring a forward-auth header (an
// SSO proxy in front of the app) over saarthi's own session cookie — if
// you're running behind Authentik/Authelia, that identity always wins over
// any local account of the same name, so there's exactly one source of
// truth per deployment rather than two systems that could disagree.
func (s *Server) identify(r *http.Request) (string, bool) {
	if user := strings.TrimSpace(r.Header.Get(s.cfg.AuthHeaderName)); user != "" {
		return user, true
	}
	if s.cfg.AuthDevUser != "" {
		return s.cfg.AuthDevUser, true
	}
	if c, err := r.Cookie(session.CookieName); err == nil {
		if user, ok := s.sessions.Lookup(c.Value); ok {
			return user, true
		}
	}
	return "", false
}

func (s *Server) isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// requireAuthPage gates a browser-facing page: with no accounts yet it
// sends everyone to the setup wizard; with accounts but no valid identity
// it sends the browser to the login page.
func (s *Server) requireAuthPage(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.accounts.Count() == 0 {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		user, ok := s.identify(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		s.mgr.EnsureUser(user)
		next(w, r.WithContext(auth.WithUser(r.Context(), user)))
	}
}

// requireAuthAPI gates a JSON endpoint the same way but responds with
// status codes instead of redirects, since the caller is fetch()/XHR, not
// a browser navigation.
func (s *Server) requireAuthAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.accounts.Count() == 0 {
			http.Error(w, "setup required", http.StatusServiceUnavailable)
			return
		}
		user, ok := s.identify(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.mgr.EnsureUser(user)
		next(w, r.WithContext(auth.WithUser(r.Context(), user)))
	}
}
