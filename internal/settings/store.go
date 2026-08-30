// Package settings persists two kinds of state as plain JSON files under a
// data directory:
// (1) global toggles for host-wide singleton widgets (cpu, mem, net, ...),
// shared by every user since they describe the machine itself, in one
// small global.json; and
// (2) per-user data — the plugin instances a user has configured, their
// API key vault, their saved dashboard layout, and their public share
// token — each user in their own users/<username>.json file, read lazily
// the first time that user is seen (see Manager.EnsureUser) rather than
// all loaded up front, and cached in memory afterward.
package settings

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// PluginSettings is a global (host-wide) singleton widget's saved state.
type PluginSettings struct {
	Enabled bool              `json:"enabled"`
	Values  map[string]string `json:"values,omitempty"`
}

// Instance is one user-created copy of an instantiable plugin type
// (identified by Plugin, e.g. "traefik"), with its own settings values.
// Secret-type fields are never stored directly here — CredentialRefs
// points at a named entry in the user's Credentials vault instead, so one
// API key can be entered once and reused by multiple instances.
type Instance struct {
	Plugin         string            `json:"plugin"`
	Name           string            `json:"name"`
	Enabled        bool              `json:"enabled"`
	Values         map[string]string `json:"values,omitempty"`
	CredentialRefs map[string]string `json:"credential_refs,omitempty"`
}

// Credential is one named secret a user has entered once on the Settings
// page's "API keys" section, tagged to the plugin type + field it's for so
// only compatible instances can select it.
type Credential struct {
	Plugin   string `json:"plugin"`
	FieldKey string `json:"field_key"`
	Label    string `json:"label"`
	Value    string `json:"value"`
}

// LayoutItem places one widget on a user's dashboard grid. Ref is either
// "builtin:<id>" (a shared host-wide widget) or "instance:<instanceID>"
// (one of this same user's own plugin instances).
type LayoutItem struct {
	Ref string `json:"ref"`
	X   int    `json:"x"`
	Y   int    `json:"y"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

// UserData is everything one user owns — the unit persisted to one
// users/<username>.json file, and the unit exported/imported by the
// backup/restore feature.
type UserData struct {
	Instances   map[string]Instance   `json:"instances,omitempty"`
	Credentials map[string]Credential `json:"credentials,omitempty"`
	Layout      []LayoutItem          `json:"layout,omitempty"`
	ShareToken  string                `json:"share_token,omitempty"`
	SharePublic bool                  `json:"share_public"`
	// PublicRefs marks which widgets this user has opted into showing on
	// their public share link — independent of private layout placement.
	PublicRefs map[string]bool `json:"public_refs,omitempty"`
}

func emptyUserData() UserData {
	return UserData{
		Instances:   map[string]Instance{},
		Credentials: map[string]Credential{},
		PublicRefs:  map[string]bool{},
	}
}

func (u UserData) normalized() UserData {
	if u.Instances == nil {
		u.Instances = map[string]Instance{}
	}
	if u.Credentials == nil {
		u.Credentials = map[string]Credential{}
	}
	if u.PublicRefs == nil {
		u.PublicRefs = map[string]bool{}
	}
	return u
}

// clone returns a copy of u whose top-level maps/slice are independent of
// u's — used when handing a UserData out of the store's cache, since the
// cache entry stays live and mutable (SetInstance et al. write into it
// under s.mu) while callers like Manager.ListInstances/Metrics range over
// their copy with no lock held. Without this, a concurrent read and write
// of the exact same map is a fatal "concurrent map read and map write"
// crash, not just a data race.
func (u UserData) clone() UserData {
	out := u
	out.Instances = make(map[string]Instance, len(u.Instances))
	for k, v := range u.Instances {
		out.Instances[k] = v
	}
	out.Credentials = make(map[string]Credential, len(u.Credentials))
	for k, v := range u.Credentials {
		out.Credentials[k] = v
	}
	out.PublicRefs = make(map[string]bool, len(u.PublicRefs))
	for k, v := range u.PublicRefs {
		out.PublicRefs[k] = v
	}
	out.Layout = append([]LayoutItem(nil), u.Layout...)
	return out
}

// Store is a thread-safe, disk-backed settings table rooted at a data
// directory: <dir>/global.json and <dir>/users/<username>.json.
type Store struct {
	dir string

	mu     sync.RWMutex
	global map[string]PluginSettings
	users  map[string]UserData // in-memory cache of users loaded so far
}

var usernameSafe = regexp.MustCompile(`[^a-zA-Z0-9_.@-]`)

// userFilename maps a username to a safe on-disk filename, since usernames
// come from an external auth proxy and shouldn't be trusted as raw path
// components.
func userFilename(username string) string {
	return usernameSafe.ReplaceAllString(username, "_") + ".json"
}

func (s *Store) globalPath() string { return filepath.Join(s.dir, "global.json") }
func (s *Store) userPath(username string) string {
	return filepath.Join(s.dir, "users", userFilename(username))
}

// Open prepares a Store rooted at dir, loading global.json if present.
// Per-user files are read lazily (see User/loadUser) rather than all at
// once, so instance counts scale with active users, not total ever-seen
// users. dir is created if missing.
func Open(dir string) (*Store, error) {
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(filepath.Join(dir, "users"), 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, global: map[string]PluginSettings{}, users: map[string]UserData{}}

	b, err := os.ReadFile(s.globalPath())
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return nil, err
	case len(b) > 0:
		var g map[string]PluginSettings
		if err := json.Unmarshal(b, &g); err != nil {
			return nil, err
		}
		s.global = g
	}
	return s, nil
}

func writeJSONFile(path string, v any) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	// os.Rename can transiently fail on Windows with "Access is denied" if
	// another process (an AV scanner, a cloud-sync client watching the
	// containing folder, ...) briefly holds the destination file open.
	// Retry a few times, then fall back to a plain (non-atomic) overwrite.
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		if renameErr = os.Rename(tmp, path); renameErr == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	if writeErr := os.WriteFile(path, b, 0o600); writeErr == nil {
		_ = os.Remove(tmp)
		return nil
	}
	return renameErr
}

// --- global (host-wide singleton) plugin settings ---

func (s *Store) GetGlobal(id string) (PluginSettings, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ps, ok := s.global[id]
	return ps, ok
}

func (s *Store) SetGlobal(id string, ps PluginSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.global[id] = ps
	return writeJSONFile(s.globalPath(), s.global)
}

// --- per-user data ---

// IsUserLoaded reports whether a user's file has already been read into
// the in-memory cache this process run — used by Manager.EnsureUser to
// spawn a user's plugin instances exactly once, the first time they're
// seen, rather than re-scanning on every request.
func (s *Store) IsUserLoaded(username string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.users[username]
	return ok
}

// loadUser reads a user's file from disk into the cache if not already
// cached. Must be called with s.mu held for writing, or via User()/user().
func (s *Store) loadUserLocked(username string) UserData {
	if u, ok := s.users[username]; ok {
		return u
	}
	b, err := os.ReadFile(s.userPath(username))
	var u UserData
	if err == nil && len(b) > 0 {
		_ = json.Unmarshal(b, &u) // corrupt file -> fall back to empty rather than fail the request
	}
	u = u.normalized()
	if u.Instances == nil && u.Credentials == nil {
		u = emptyUserData()
	}
	s.users[username] = u
	return u
}

// User returns a user's data, loading it from disk on first access this
// run and caching it afterward. The returned value is an independent copy
// (see clone) — callers are free to range over it without holding s.mu.
func (s *Store) User(username string) UserData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadUserLocked(username).clone()
}

func (s *Store) saveUserLocked(username string, u UserData) error {
	s.users[username] = u
	return writeJSONFile(s.userPath(username), u)
}

// SetInstance creates or updates one of a user's plugin instances.
func (s *Store) SetInstance(username, instanceID string, inst Instance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	u.Instances[instanceID] = inst
	return s.saveUserLocked(username, u)
}

// DeleteInstance removes one of a user's plugin instances and drops any
// layout/public-visibility entries referencing it.
func (s *Store) DeleteInstance(username, instanceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	delete(u.Instances, instanceID)
	ref := "instance:" + instanceID
	filtered := u.Layout[:0]
	for _, item := range u.Layout {
		if item.Ref != ref {
			filtered = append(filtered, item)
		}
	}
	u.Layout = filtered
	delete(u.PublicRefs, ref)
	return s.saveUserLocked(username, u)
}

// SetCredential creates or updates one of a user's stored API keys/secrets.
func (s *Store) SetCredential(username, credID string, cred Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	u.Credentials[credID] = cred
	return s.saveUserLocked(username, u)
}

// DeleteCredential removes a stored credential. Any instance still
// referencing it will simply see that field become unresolved (empty) on
// its next resolve, surfacing as "not configured" rather than crashing.
func (s *Store) DeleteCredential(username, credID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	delete(u.Credentials, credID)
	return s.saveUserLocked(username, u)
}

// SetLayout replaces a user's saved dashboard layout.
func (s *Store) SetLayout(username string, layout []LayoutItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	u.Layout = layout
	return s.saveUserLocked(username, u)
}

// SetPublicRef marks whether one widget should appear on a user's public
// share link.
func (s *Store) SetPublicRef(username, ref string, public bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	if public {
		u.PublicRefs[ref] = true
	} else {
		delete(u.PublicRefs, ref)
	}
	return s.saveUserLocked(username, u)
}

// EnsureShareToken returns a user's public share token, generating and
// persisting one on first use.
func (s *Store) EnsureShareToken(username string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	if u.ShareToken != "" {
		return u.ShareToken, nil
	}
	tok, err := randomToken()
	if err != nil {
		return "", err
	}
	u.ShareToken = tok
	if err := s.saveUserLocked(username, u); err != nil {
		return "", err
	}
	return tok, nil
}

// RegenerateShareToken replaces a user's share token with a new one,
// invalidating the old public URL.
func (s *Store) RegenerateShareToken(username string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	tok, err := randomToken()
	if err != nil {
		return "", err
	}
	u.ShareToken = tok
	if err := s.saveUserLocked(username, u); err != nil {
		return "", err
	}
	return tok, nil
}

// SetSharePublic toggles whether a user's share link is currently active.
func (s *Store) SetSharePublic(username string, public bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.loadUserLocked(username)
	u.SharePublic = public
	return s.saveUserLocked(username, u)
}

// UserByShareToken finds the username owning a given share token, if any.
// Unlike other lookups this must check disk, not just the in-memory cache,
// since the owning user may not have made any request (and so never been
// lazily loaded) since this process started — a share link should keep
// working across restarts regardless of who else has logged in.
func (s *Store) UserByShareToken(token string) (username string, public bool, ok bool) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "users"))
	if err != nil {
		return "", false, false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, "users", e.Name()))
		if err != nil {
			continue
		}
		var u UserData
		if json.Unmarshal(b, &u) != nil {
			continue
		}
		if u.ShareToken == token {
			uname := strings.TrimSuffix(e.Name(), ".json")
			return uname, u.SharePublic, true
		}
	}
	return "", false, false
}

// --- backup / restore ---

// ExportUser returns a user's full data for download as a backup file.
func (s *Store) ExportUser(username string) UserData {
	return s.User(username)
}

// ImportUser overwrites a user's data from a previously exported backup.
func (s *Store) ImportUser(username string, data UserData) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveUserLocked(username, data.normalized())
}

func randomToken() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
