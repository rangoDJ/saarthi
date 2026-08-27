// Package auth carries the authenticated username through a request's
// context. Identity itself can come from either a forward-auth header (an
// SSO proxy like Authentik/Authelia sitting in front of the app) or
// saarthi's own local login system (internal/localauth + internal/session)
// — see internal/api/authflow.go for the resolution order between the two.
package auth

import "context"

type ctxKey int

const userKey ctxKey = iota

// WithUser returns a context carrying the authenticated username.
func WithUser(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, userKey, username)
}

// UserFromContext returns the authenticated username, if any.
func UserFromContext(ctx context.Context) (string, bool) {
	u, ok := ctx.Value(userKey).(string)
	return u, ok
}
