package api

import (
	"net/http"
	"net/url"

	"github.com/rangoDJ/saarthi/internal/session"
)

// --- setup wizard: only reachable while zero accounts exist ---

func (s *Server) handleSetupPage(w http.ResponseWriter, r *http.Request) {
	if s.accounts.Count() > 0 {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.renderPage(w, "setup.html", map[string]any{"Error": r.URL.Query().Get("error")})
}

func (s *Server) handleSetupSubmit(w http.ResponseWriter, r *http.Request) {
	if s.accounts.Count() > 0 {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/setup?error=invalid+form", http.StatusSeeOther)
		return
	}
	username := r.FormValue("username")
	password := r.FormValue("password")
	if password != r.FormValue("confirm") {
		http.Redirect(w, r, "/setup?error=passwords+do+not+match", http.StatusSeeOther)
		return
	}
	acc, err := s.accounts.Create(username, password, true)
	if err != nil {
		http.Redirect(w, r, "/setup?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	s.startSession(w, r, acc.Username)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --- login ---

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if s.accounts.Count() == 0 {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	if _, _, ok := s.identify(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.renderPage(w, "login.html", map[string]any{
		"Error":        r.URL.Query().Get("error"),
		"AllowSignups": s.cfg.AllowSignups,
	})
}

func (s *Server) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/login?error=invalid+form", http.StatusSeeOther)
		return
	}
	acc, err := s.accounts.Verify(r.FormValue("username"), r.FormValue("password"))
	if err != nil {
		http.Redirect(w, r, "/login?error=incorrect+username+or+password", http.StatusSeeOther)
		return
	}
	s.startSession(w, r, acc.Username)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --- signup ---

func (s *Server) handleSignupPage(w http.ResponseWriter, r *http.Request) {
	if s.accounts.Count() == 0 {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	if !s.cfg.AllowSignups {
		s.renderPage(w, "signup.html", map[string]any{"Disabled": true})
		return
	}
	s.renderPage(w, "signup.html", map[string]any{"Error": r.URL.Query().Get("error")})
}

func (s *Server) handleSignupSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowSignups {
		http.Error(w, "signups are disabled on this instance", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/signup?error=invalid+form", http.StatusSeeOther)
		return
	}
	username := r.FormValue("username")
	password := r.FormValue("password")
	if password != r.FormValue("confirm") {
		http.Redirect(w, r, "/signup?error=passwords+do+not+match", http.StatusSeeOther)
		return
	}
	acc, err := s.accounts.Create(username, password, false)
	if err != nil {
		http.Redirect(w, r, "/signup?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	s.startSession(w, r, acc.Username)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --- logout ---

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(session.CookieName); err == nil {
		s.sessions.Delete(c.Value)
	}
	session.ClearCookie(w, s.isSecureRequest(r))
	// Clearing the local cookie only ends a saarthi-native session — it's a
	// no-op for an identity supplied by a forward-auth proxy, whose own
	// session persists at the proxy. If configured, send the browser there
	// too so "log out" actually ends the SSO session as well.
	if s.cfg.AuthentikLogoutURL != "" {
		http.Redirect(w, r, s.cfg.AuthentikLogoutURL, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, username string) {
	token, err := s.sessions.Create(username)
	if err != nil {
		http.Error(w, "failed to start session", http.StatusInternalServerError)
		return
	}
	session.SetCookie(w, token, s.isSecureRequest(r))
}
