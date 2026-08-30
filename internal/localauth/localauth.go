// Package localauth is saarthi's own optional login system: a small
// bcrypt-backed account store, used when no forward-auth proxy (Authentik,
// Authelia, ...) is in front of the app. The very first account created
// (via the /setup wizard, only reachable while zero accounts exist) is
// always an admin; every account after that is created via /signup and is
// a regular user, unless signups are disabled.
package localauth

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

type Account struct {
	Username     string    `json:"username"`
	PasswordHash string    `json:"password_hash"`
	IsAdmin      bool      `json:"is_admin"`
	CreatedAt    time.Time `json:"created_at"`
}

type file struct {
	Accounts map[string]Account `json:"accounts"`
}

// Store is a thread-safe, disk-backed account table.
type Store struct {
	path string
	mu   sync.RWMutex
	data file

	attemptsMu sync.Mutex
	attempts   map[string]*attemptState
}

var (
	ErrExists      = errors.New("an account with that username already exists")
	ErrNotFound    = errors.New("no such account")
	ErrBadPassword = errors.New("incorrect password")
	ErrLockedOut   = errors.New("too many failed attempts, try again shortly")
	ErrWeakInput   = errors.New("username and password are required (username may contain only letters, numbers, and _ . @ -), and the password must be at least 8 characters")
)

// validUsername mirrors settings.usernameSafe's allowed charset, so an
// account created here is always safe to use as-is anywhere a username
// flows into a filename, HTTP header, or similar trust boundary.
var validUsername = regexp.MustCompile(`^[a-zA-Z0-9_.@-]+$`)

// attemptState tracks failed login attempts for one username, to slow down
// online brute-forcing.
type attemptState struct {
	fails       int
	lockedUntil time.Time
}

const (
	maxFailedAttempts = 5
	lockoutDuration   = 15 * time.Second
)

// dummyHash is compared against on every login for a username that doesn't
// exist, so Verify takes roughly the same time whether or not the account
// is real — otherwise the fast "no such account" path (a map lookup) versus
// the slow "wrong password" path (a bcrypt compare) leaks which usernames
// are registered via response timing.
var dummyHash = mustHash("saarthi-constant-time-placeholder")

func mustHash(password string) string {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return string(h)
}

// Open loads the account store from path, creating it empty if missing.
func Open(path string) (*Store, error) {
	s := &Store{path: path, data: file{Accounts: map[string]Account{}}, attempts: map[string]*attemptState{}}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &s.data); err != nil {
			return nil, err
		}
		if s.data.Accounts == nil {
			s.data.Accounts = map[string]Account{}
		}
	}
	return s, nil
}

// Count returns how many accounts exist — zero means the instance hasn't
// been set up yet and every request should be routed to the setup wizard.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data.Accounts)
}

func normalize(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

// Create adds a new account. The caller decides isAdmin — the setup wizard
// always passes true (for the first account only), /signup always passes
// false.
func (s *Store) Create(username, password string, isAdmin bool) (Account, error) {
	username = normalize(username)
	if username == "" || len(password) < 8 || !validUsername.MatchString(username) {
		return Account{}, ErrWeakInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.data.Accounts[username]; exists {
		return Account{}, ErrExists
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return Account{}, err
	}
	acc := Account{Username: username, PasswordHash: string(hash), IsAdmin: isAdmin, CreatedAt: time.Now()}
	s.data.Accounts[username] = acc
	if err := s.saveLocked(); err != nil {
		return Account{}, err
	}
	return acc, nil
}

// Verify checks a login attempt and returns the account on success.
func (s *Store) Verify(username, password string) (Account, error) {
	username = normalize(username)
	if s.lockedOut(username) {
		return Account{}, ErrLockedOut
	}

	s.mu.RLock()
	acc, ok := s.data.Accounts[username]
	s.mu.RUnlock()

	// Always run the bcrypt compare, even for a username that doesn't
	// exist, against a fixed dummy hash — see dummyHash's comment.
	hash := dummyHash
	if ok {
		hash = acc.PasswordHash
	}
	match := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil

	if !ok {
		s.recordFailure(username)
		return Account{}, ErrNotFound
	}
	if !match {
		s.recordFailure(username)
		return Account{}, ErrBadPassword
	}
	s.recordSuccess(username)
	return acc, nil
}

// lockedOut reports whether username is currently locked out after too many
// recent failed attempts.
func (s *Store) lockedOut(username string) bool {
	s.attemptsMu.Lock()
	defer s.attemptsMu.Unlock()
	st, ok := s.attempts[username]
	return ok && time.Now().Before(st.lockedUntil)
}

func (s *Store) recordFailure(username string) {
	s.attemptsMu.Lock()
	defer s.attemptsMu.Unlock()
	st, ok := s.attempts[username]
	if !ok {
		st = &attemptState{}
		s.attempts[username] = st
	}
	st.fails++
	if st.fails >= maxFailedAttempts {
		st.lockedUntil = time.Now().Add(lockoutDuration)
		st.fails = 0
	}
}

func (s *Store) recordSuccess(username string) {
	s.attemptsMu.Lock()
	delete(s.attempts, username)
	s.attemptsMu.Unlock()
}

func (s *Store) saveLocked() error {
	if dir := filepath.Dir(s.path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	// See internal/settings/store.go for why this retries: a transient
	// Windows/AV/cloud-sync file lock on rename is otherwise fatal.
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		if renameErr = os.Rename(tmp, s.path); renameErr == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	if writeErr := os.WriteFile(s.path, b, 0o600); writeErr == nil {
		_ = os.Remove(tmp)
		return nil
	}
	return renameErr
}
