// Package auth identifies the calling user from a forward-auth header
// (e.g. Authentik's X-Authentik-Username, or any reverse-proxy-injected
// identity header) rather than this app owning any password/session
// system itself. Deploy this dashboard behind Authentik/Traefik
// forward-auth (or an equivalent SSO proxy) that authenticates the request
// and injects the header before it reaches this app.
package auth

import (
	"context"
	"net/http"
	"strings"
)

type ctxKey int

const userKey ctxKey = iota

// Config controls which header carries the authenticated username, plus an
// optional development fallback for running without a proxy in front.
type Config struct {
	HeaderName string
	DevUser    string // if set and HeaderName is absent, use this instead of rejecting
}

// Middleware extracts the username from cfg.HeaderName and stores it in the
// request context. Requests with no identifiable user are rejected with
// 401, since every protected route needs to know whose data to serve —
// there is no anonymous authenticated state, only the separate public
// /share/{token} routes which never pass through this middleware.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user := strings.TrimSpace(r.Header.Get(cfg.HeaderName))
			if user == "" {
				user = strings.TrimSpace(cfg.DevUser)
			}
			if user == "" {
				http.Error(w, "unauthorized: no identity header from the auth proxy", http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), userKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// UserFromContext returns the authenticated username, if any.
func UserFromContext(ctx context.Context) (string, bool) {
	u, ok := ctx.Value(userKey).(string)
	return u, ok
}
