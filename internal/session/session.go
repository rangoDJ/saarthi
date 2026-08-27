// Package session is a minimal in-memory session store for saarthi's local
// login system. Sessions are intentionally not persisted to disk: losing
// them on restart just means logging in again, which is a fine tradeoff
// for a homelab tool and avoids ever writing session tokens to storage.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

const (
	CookieName = "saarthi_session"
	ttl        = 30 * 24 * time.Hour
)

type entry struct {
	username string
	expires  time.Time
}

type Store struct {
	mu       sync.RWMutex
	sessions map[string]entry
}

func New() *Store { return &Store{sessions: map[string]entry{}} }

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Create starts a new session for username and returns its token.
func (s *Store) Create(username string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.sessions[token] = entry{username: username, expires: time.Now().Add(ttl)}
	s.mu.Unlock()
	return token, nil
}

// Lookup returns the username for a valid, unexpired session token.
func (s *Store) Lookup(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	s.mu.RLock()
	e, ok := s.sessions[token]
	s.mu.RUnlock()
	if !ok || time.Now().After(e.expires) {
		return "", false
	}
	return e.username, true
}

// Delete ends a session (logout).
func (s *Store) Delete(token string) {
	s.mu.Lock()
	delete(s.sessions, token)
	s.mu.Unlock()
}

// SetCookie writes the session cookie on a response.
func SetCookie(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl.Seconds()),
	})
}

// ClearCookie removes the session cookie (logout).
func ClearCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
