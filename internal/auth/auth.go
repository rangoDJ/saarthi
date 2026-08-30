// Package auth carries the authenticated username through a request's
// context. Identity itself can come from either a forward-auth header (an
// SSO proxy like Authentik/Authelia sitting in front of the app) or
// saarthi's own local login system (internal/localauth + internal/session)
// — see internal/api/authflow.go for the resolution order between the two.
package auth

import "context"

type ctxKey int

const (
	userKey ctxKey = iota
	metaKey
)

// Meta carries identity details beyond the bare username that a forward-auth
// proxy (Authentik, Authelia, ...) may supply alongside its identity header,
// plus which auth path actually resolved the request. Optional: a handler
// that only needs the username can keep using WithUser/UserFromContext.
type Meta struct {
	Source      string // "header" (forward-auth) or "session" (local login)
	DisplayName string
	Email       string
	IsAdmin     bool
}

// WithUser returns a context carrying the authenticated username.
func WithUser(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, userKey, username)
}

// UserFromContext returns the authenticated username, if any.
func UserFromContext(ctx context.Context) (string, bool) {
	u, ok := ctx.Value(userKey).(string)
	return u, ok
}

// WithMeta attaches identity Meta to a context already carrying a username.
func WithMeta(ctx context.Context, m Meta) context.Context {
	return context.WithValue(ctx, metaKey, m)
}

// MetaFromContext returns the identity Meta attached by WithMeta, or the
// zero value if none was attached (e.g. in a test that only calls WithUser).
func MetaFromContext(ctx context.Context) Meta {
	m, _ := ctx.Value(metaKey).(Meta)
	return m
}
