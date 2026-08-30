package api

import (
	"net"
	"net/http"
	"strings"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/session"
)

// identify resolves the calling user, preferring a forward-auth header (an
// SSO proxy in front of the app) over saarthi's own session cookie — if
// you're running behind Authentik/Authelia, that identity always wins over
// any local account of the same name, so there's exactly one source of
// truth per deployment rather than two systems that could disagree. The
// header is only trusted at all when TrustAuthHeader is explicitly enabled
// (see config.Config.TrustAuthHeader) and, if AuthHeaderTrustedCIDRs is
// set, only from a matching remote address — otherwise any client that can
// reach this process directly, not just requests actually proxied through
// the SSO layer, could set that header itself and impersonate any user.
// The returned auth.Meta records which path resolved the request and any
// passthrough display fields the proxy supplied.
func (s *Server) identify(r *http.Request) (string, auth.Meta, bool) {
	if s.cfg.TrustAuthHeader && s.headerTrustedFrom(r) {
		for _, headerName := range s.cfg.AuthHeaderNames {
			user := strings.TrimSpace(r.Header.Get(headerName))
			if user == "" {
				continue
			}
			return user, s.headerMeta(r), true
		}
	}
	// AuthHeaderExclusive means "SSO only": don't fall back to a local
	// session even if one exists, so DASHBOARD_TRUST_AUTH_HEADER=true plus
	// this flag fully retires local login rather than just preferring the
	// header when present.
	if s.cfg.AuthHeaderExclusive {
		return "", auth.Meta{}, false
	}
	if c, err := r.Cookie(session.CookieName); err == nil {
		if user, ok := s.sessions.Lookup(c.Value); ok {
			return user, auth.Meta{Source: "session"}, true
		}
	}
	return "", auth.Meta{}, false
}

// headerMeta builds the passthrough identity Meta for a request that
// resolved via the forward-auth header — display name/email if the proxy
// sets those headers too, and an admin flag if the proxy's groups header
// includes AuthAdminGroup. None of this is used for access control beyond
// the admin flag; it's display-only passthrough otherwise.
func (s *Server) headerMeta(r *http.Request) auth.Meta {
	meta := auth.Meta{Source: "header"}
	if s.cfg.AuthNameHeader != "" {
		meta.DisplayName = strings.TrimSpace(r.Header.Get(s.cfg.AuthNameHeader))
	}
	if s.cfg.AuthEmailHeader != "" {
		meta.Email = strings.TrimSpace(r.Header.Get(s.cfg.AuthEmailHeader))
	}
	if s.cfg.AuthGroupsHeader != "" && s.cfg.AuthAdminGroup != "" {
		for _, g := range strings.Split(r.Header.Get(s.cfg.AuthGroupsHeader), ",") {
			if strings.TrimSpace(g) == s.cfg.AuthAdminGroup {
				meta.IsAdmin = true
				break
			}
		}
	}
	return meta
}

// headerTrustedFrom reports whether r's remote address may supply the
// forward-auth identity header, per AuthHeaderTrustedCIDRs. An empty list
// (the default) means "any remote" — the original, simpler behavior;
// setting it narrows TrustAuthHeader to only the proxy's own address(es).
func (s *Server) headerTrustedFrom(r *http.Request) bool {
	if len(s.cfg.AuthHeaderTrustedCIDRs) == 0 {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, entry := range s.cfg.AuthHeaderTrustedCIDRs {
		if strings.Contains(entry, "/") {
			if _, network, err := net.ParseCIDR(entry); err == nil && network.Contains(ip) {
				return true
			}
			continue
		}
		if single := net.ParseIP(entry); single != nil && single.Equal(ip) {
			return true
		}
	}
	return false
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
		user, meta, ok := s.identify(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		s.mgr.EnsureUser(user)
		s.log.Debug("identity resolved", "user", user, "source", meta.Source, "path", r.URL.Path)
		ctx := auth.WithMeta(auth.WithUser(r.Context(), user), meta)
		next(w, r.WithContext(ctx))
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
		user, meta, ok := s.identify(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.mgr.EnsureUser(user)
		s.log.Debug("identity resolved", "user", user, "source", meta.Source, "path", r.URL.Path)
		ctx := auth.WithMeta(auth.WithUser(r.Context(), user), meta)
		next(w, r.WithContext(ctx))
	}
}
