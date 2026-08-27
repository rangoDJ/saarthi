// Package manager resolves every widget's effective active state — both
// the host-wide singleton widgets (cpu, mem, net, ...) shared by all users,
// and the per-user plugin instances each user configures for themselves
// (their own Traefik URL, their own weather location) — and keeps the
// scheduler in sync with it. It is the single place that decides "is this
// widget on right now" so the API and the collection scheduler never
// disagree.
package manager

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
	"github.com/rangoDJ/saarthi/internal/scheduler"
	"github.com/rangoDJ/saarthi/internal/settings"
)

// State is one widget's current resolved status.
type State struct {
	Widget plugin.Widget
	Active bool
	Reason string
}

// instanceKey is the globally-unique scheduler/registry key for a user's
// plugin instance, namespaced by owner so two users can each have an
// instance short-id "home" without colliding.
func instanceKey(user, id string) string { return "inst:" + user + ":" + id }

type instanceEntry struct {
	owner  string
	id     string // short, user-scoped id (as stored in settings.Instance)
	widget plugin.Widget
}

type Manager struct {
	ctx   context.Context
	log   *slog.Logger
	cfg   plugin.Config
	store *settings.Store
	sched *scheduler.Scheduler

	mu            sync.RWMutex
	globalOrder   []string
	globalStates  map[string]State
	instances     map[string]instanceEntry // keyed by instanceKey(user, id)
	instanceState map[string]State         // keyed by instanceKey(user, id)
	loadedUsers   map[string]bool
}

func New(ctx context.Context, log *slog.Logger, cfg plugin.Config, store *settings.Store, sched *scheduler.Scheduler) *Manager {
	return &Manager{
		ctx: ctx, log: log, cfg: cfg, store: store, sched: sched,
		globalStates:  map[string]State{},
		instances:     map[string]instanceEntry{},
		instanceState: map[string]State{},
		loadedUsers:   map[string]bool{},
	}
}

// InitAll resolves every registered global singleton widget's starting
// state. Per-user plugin instances are NOT loaded here — each user's data
// lives in its own file and is only read the first time that user is seen
// (see EnsureUser), so instance counts scale with active users rather than
// every user who's ever logged in. Call once at startup after all plugin
// packages have been blank-imported.
func (m *Manager) InitAll() {
	for _, w := range plugin.All() {
		m.globalOrder = append(m.globalOrder, w.ID())
		m.resolveGlobal(w)
	}
	go m.redetectLoop()
}

// EnsureUser loads a user's saved plugin instances and starts collecting
// for any that resolve active, the first time that user is seen this
// process run. Safe to call on every request — a no-op after the first
// call for a given user. Wired into the HTTP layer so a user's widgets
// come alive "on the fly" at login rather than requiring a restart or an
// upfront full-instance-list scan.
func (m *Manager) EnsureUser(user string) {
	m.mu.Lock()
	if m.loadedUsers[user] {
		m.mu.Unlock()
		return
	}
	m.loadedUsers[user] = true
	m.mu.Unlock()
	m.loadUserInstances(user)
}

func (m *Manager) findGlobal(id string) plugin.Widget {
	for _, w := range plugin.All() {
		if w.ID() == id {
			return w
		}
	}
	return nil
}

// safeDetect calls a widget's Detect and converts a panic into a
// not-active/reason result instead of letting it propagate. A panic in any
// goroutine crashes the whole Go process, and Detect is exactly the kind of
// method — third-party-writable, making live network calls to unpredictable
// external services — where a bug (nil pointer, out-of-range slice access,
// ...) is easy to introduce and must never be able to take down every other
// user's dashboard along with it.
func safeDetect(w plugin.Widget, ctx context.Context, cfg plugin.Config) (active bool, reason string) {
	defer func() {
		if r := recover(); r != nil {
			active, reason = false, fmt.Sprintf("panic in Detect: %v", r)
		}
	}()
	return w.Detect(ctx, cfg)
}

// --- global (host-wide singleton) widgets ---

func (m *Manager) resolveGlobal(w plugin.Widget) {
	id := w.ID()
	ps, explicit := m.store.GetGlobal(id)
	enabled := true
	if explicit {
		enabled = ps.Enabled
	}

	var active bool
	var reason string
	if !enabled {
		reason = "disabled"
	} else {
		active, reason = safeDetect(w, m.ctx, m.cfg)
	}

	m.mu.Lock()
	prev, hadPrev := m.globalStates[id]
	m.globalStates[id] = State{Widget: w, Active: active, Reason: reason}
	m.mu.Unlock()

	if hadPrev && prev.Active == active {
		return
	}
	m.applyScheduling(id, w, active)
	m.log.Info("global widget state resolved", "widget", id, "active", active, "reason", reason)
}

func (m *Manager) applyScheduling(key string, w plugin.Widget, active bool) {
	if c, ok := w.(plugin.Collector); ok {
		if active {
			m.sched.StartOne(m.ctx, c)
		} else {
			m.sched.StopOne(key)
		}
	}
}

// GlobalStates returns every global widget's current status, in
// registration order.
func (m *Manager) GlobalStates() []State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]State, 0, len(m.globalOrder))
	for _, id := range m.globalOrder {
		out = append(out, m.globalStates[id])
	}
	return out
}

func (m *Manager) GlobalEnabled(id string) bool {
	ps, explicit := m.store.GetGlobal(id)
	if !explicit {
		return true
	}
	return ps.Enabled
}

var ErrNotFound = errors.New("plugin not found")

// SetGlobalEnabled toggles a host-wide singleton widget on or off.
func (m *Manager) SetGlobalEnabled(id string, enabled bool) error {
	w := m.findGlobal(id)
	if w == nil {
		return ErrNotFound
	}
	if err := m.store.SetGlobal(id, settings.PluginSettings{Enabled: enabled}); err != nil {
		return err
	}
	m.resolveGlobal(w)
	return nil
}

// --- per-user plugin instances ---

func (m *Manager) loadUserInstances(user string) {
	data := m.store.User(user)
	for id, inst := range data.Instances {
		m.spawnInstance(user, id, inst)
	}
}

// resolvedValues merges an instance's plain (non-secret) Values with its
// secret fields resolved from the user's Credentials vault via
// CredentialRefs, producing the full value set a widget's ApplySettings
// actually needs. A CredentialRef pointing at a deleted/missing credential
// simply resolves to "", which surfaces as "not configured" rather than a
// crash — the fix is just re-selecting a credential in the UI.
func (m *Manager) resolvedValues(user string, inst settings.Instance) map[string]string {
	return m.resolveValuesFor(user, inst.Values, inst.CredentialRefs)
}

// resolveValuesFor does the same merge as resolvedValues but for a raw
// values/credentialRefs pair not yet (or never) saved as a settings.Instance
// — used by TestInstance to validate/probe a connection before the user
// has actually clicked Save.
func (m *Manager) resolveValuesFor(user string, values, credentialRefs map[string]string) map[string]string {
	data := m.store.User(user)
	out := make(map[string]string, len(values)+len(credentialRefs))
	for k, v := range values {
		out[k] = v
	}
	for field, credID := range credentialRefs {
		out[field] = data.Credentials[credID].Value
	}
	return out
}

func (m *Manager) spawnInstance(user, id string, inst settings.Instance) {
	w, ok := plugin.NewInstance(inst.Plugin, instanceKey(user, id))
	if !ok {
		m.log.Warn("unknown plugin type for saved instance", "user", user, "instance", id, "plugin", inst.Plugin)
		return
	}
	if c, ok := w.(plugin.Configurable); ok {
		if err := c.ApplySettings(m.resolvedValues(user, inst)); err != nil {
			m.log.Warn("saved instance settings rejected", "user", user, "instance", id, "error", err)
		}
	}
	key := instanceKey(user, id)
	m.mu.Lock()
	m.instances[key] = instanceEntry{owner: user, id: id, widget: w}
	m.mu.Unlock()
	m.resolveInstance(user, id)
}

// resolveInstance (re)computes one instance's active state, including
// calling its Detect() — which for most instance types (Traefik, Immich,
// Nextcloud, ...) makes a real network call to an external service and can
// take seconds, or its full client timeout, to fail. That work always runs
// in its own goroutine so it never blocks the caller: not the HTTP handler
// that just created/updated the instance (so "Create" in the UI returns
// immediately instead of hanging until Immich responds or times out), and
// not redetectLoop's iteration over every other instance (so one slow
// service can't delay redetecting everyone else's).
func (m *Manager) resolveInstance(user, id string) {
	go m.resolveInstanceNow(user, id)
}

func (m *Manager) resolveInstanceNow(user, id string) {
	key := instanceKey(user, id)
	m.mu.RLock()
	entry, ok := m.instances[key]
	m.mu.RUnlock()
	if !ok {
		return
	}
	data := m.store.User(user)
	inst, ok := data.Instances[id]
	if !ok {
		return
	}
	resolved := m.resolvedValues(user, inst)

	var active bool
	var reason string
	switch {
	case !inst.Enabled:
		reason = "disabled"
	case plugin.RequiresConfiguration(entry.widget, resolved):
		reason = "not configured"
	default:
		active, reason = safeDetect(entry.widget, m.ctx, m.cfg)
	}

	m.mu.Lock()
	prev, hadPrev := m.instanceState[key]
	m.instanceState[key] = State{Widget: entry.widget, Active: active, Reason: reason}
	m.mu.Unlock()

	if hadPrev && prev.Active == active {
		return
	}
	m.applyScheduling(key, entry.widget, active)
	m.log.Info("instance state resolved", "user", user, "instance", id, "active", active, "reason", reason)
}

type InstanceView struct {
	ID             string
	Plugin         string
	Name           string
	Enabled        bool
	Active         bool
	Reason         string
	Widget         plugin.Widget
	Values         map[string]string
	CredentialRefs map[string]string
}

// ListInstances returns a user's own plugin instances with their live
// active/reason status.
func (m *Manager) ListInstances(user string) []InstanceView {
	data := m.store.User(user)
	out := make([]InstanceView, 0, len(data.Instances))
	m.mu.RLock()
	defer m.mu.RUnlock()
	for id, inst := range data.Instances {
		key := instanceKey(user, id)
		st := m.instanceState[key]
		out = append(out, InstanceView{
			ID: id, Plugin: inst.Plugin, Name: inst.Name, Enabled: inst.Enabled,
			Active: st.Active, Reason: st.Reason, Widget: m.instances[key].widget,
			Values: inst.Values, CredentialRefs: inst.CredentialRefs,
		})
	}
	return out
}

func genInstanceID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// TestInstance validates the given settings for a plugin type and runs its
// Detect() once, synchronously, without saving anything — lets the "Add
// widget" / instance-edit UI give immediate feedback ("reachable" /
// "unauthorized" / ...) instead of the user having to save blind and wait
// for the next background detection cycle. ctx bounds the whole check at
// the HTTP layer (see api.handleInstanceTest) so a slow/hanging service
// can't hold the request open indefinitely.
func (m *Manager) TestInstance(ctx context.Context, user, pluginType string, values, credentialRefs map[string]string) (bool, string, error) {
	w, ok := plugin.NewInstance(pluginType, "test")
	if !ok {
		return false, "", fmt.Errorf("unknown plugin type %q", pluginType)
	}
	c, configurable := w.(plugin.Configurable)
	if !configurable {
		return false, "", fmt.Errorf("plugin type %q does not support user instances", pluginType)
	}
	resolved := m.resolveValuesFor(user, values, credentialRefs)
	if err := c.ApplySettings(resolved); err != nil {
		return false, "", err
	}
	if plugin.RequiresConfiguration(w, resolved) {
		return false, "not configured", nil
	}
	active, reason := safeDetect(w, ctx, m.cfg)
	return active, reason, nil
}

// CreateInstance validates and saves a new plugin instance for a user, and
// immediately starts collecting if it resolves active. values holds only
// non-secret fields; credentialRefs maps each secret field key to a
// credential id from the user's vault (see CreateCredential).
func (m *Manager) CreateInstance(user, pluginType, name string, values map[string]string, credentialRefs map[string]string, enabled bool) (string, error) {
	w, ok := plugin.NewInstance(pluginType, "")
	if !ok {
		return "", fmt.Errorf("unknown plugin type %q", pluginType)
	}
	c, configurable := w.(plugin.Configurable)
	if !configurable {
		return "", fmt.Errorf("plugin type %q does not support user instances", pluginType)
	}
	inst := settings.Instance{Plugin: pluginType, Name: name, Enabled: enabled, Values: values, CredentialRefs: credentialRefs}
	if err := c.ApplySettings(m.resolvedValues(user, inst)); err != nil {
		return "", err
	}

	id, err := genInstanceID()
	if err != nil {
		return "", err
	}
	if err := m.store.SetInstance(user, id, inst); err != nil {
		return "", err
	}
	m.spawnInstance(user, id, inst)
	return id, nil
}

var ErrInstanceNotFound = errors.New("plugin instance not found")

// UpdateInstance applies new settings/enabled state to an existing instance
// and re-resolves it. values holds only non-secret fields; credentialRefs
// maps each secret field key to a credential id from the user's vault.
func (m *Manager) UpdateInstance(user, id, name string, values map[string]string, credentialRefs map[string]string, enabled bool) error {
	data := m.store.User(user)
	existing, ok := data.Instances[id]
	if !ok {
		return ErrInstanceNotFound
	}

	key := instanceKey(user, id)
	m.mu.RLock()
	entry, running := m.instances[key]
	m.mu.RUnlock()
	if !running {
		// Widget object was never spawned (e.g. unknown plugin type at
		// startup) — recreate it now.
		w, ok := plugin.NewInstance(existing.Plugin, key)
		if !ok {
			return fmt.Errorf("unknown plugin type %q", existing.Plugin)
		}
		entry = instanceEntry{owner: user, id: id, widget: w}
	}

	inst := settings.Instance{Plugin: existing.Plugin, Name: name, Enabled: enabled, Values: values, CredentialRefs: credentialRefs}
	if c, ok := entry.widget.(plugin.Configurable); ok {
		if err := c.ApplySettings(m.resolvedValues(user, inst)); err != nil {
			return err
		}
	}

	m.mu.Lock()
	m.instances[key] = entry
	m.mu.Unlock()

	if err := m.store.SetInstance(user, id, inst); err != nil {
		return err
	}
	m.resolveInstance(user, id)
	return nil
}

// DeleteInstance stops and permanently removes one of a user's plugin
// instances.
func (m *Manager) DeleteInstance(user, id string) error {
	key := instanceKey(user, id)
	m.mu.Lock()
	entry, ok := m.instances[key]
	delete(m.instances, key)
	delete(m.instanceState, key)
	m.mu.Unlock()
	if ok {
		m.sched.StopOne(key)
		_ = entry
	}
	return m.store.DeleteInstance(user, id)
}

// InstanceSecretKeys returns the settings-field keys an instance's plugin
// type marks as secret, for merge-on-save semantics in the API layer.
func (m *Manager) InstanceSecretKeys(pluginType string) map[string]bool {
	out := map[string]bool{}
	w, ok := plugin.NewInstance(pluginType, "")
	if !ok {
		return out
	}
	c, ok := w.(plugin.Configurable)
	if !ok {
		return out
	}
	for _, f := range c.SettingsFields() {
		if f.Type == plugin.FieldSecret {
			out[f.Key] = true
		}
	}
	return out
}

// --- API key vault ---
//
// Credentials are entered once on the Settings page and referenced by id
// from any number of a user's plugin instances (see Instance.CredentialRefs
// and resolvedValues), rather than re-typing the same key into every
// instance that needs it.

type CredentialView struct {
	ID       string
	Plugin   string
	FieldKey string
	Label    string
}

// ListCredentials returns a user's stored credentials without their secret
// values.
func (m *Manager) ListCredentials(user string) []CredentialView {
	data := m.store.User(user)
	out := make([]CredentialView, 0, len(data.Credentials))
	for id, c := range data.Credentials {
		out = append(out, CredentialView{ID: id, Plugin: c.Plugin, FieldKey: c.FieldKey, Label: c.Label})
	}
	return out
}

// CreateCredential stores a new named secret in a user's vault, scoped to
// the plugin type + field it's meant for.
func (m *Manager) CreateCredential(user, pluginType, fieldKey, label, value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("value is required")
	}
	id, err := genInstanceID()
	if err != nil {
		return "", err
	}
	cred := settings.Credential{Plugin: pluginType, FieldKey: fieldKey, Label: label, Value: value}
	if err := m.store.SetCredential(user, id, cred); err != nil {
		return "", err
	}
	return id, nil
}

// DeleteCredential removes a stored credential. Instances still
// referencing it will resolve that field to empty on their next check
// (surfacing as "not configured") rather than erroring.
func (m *Manager) DeleteCredential(user, id string) error {
	return m.store.DeleteCredential(user, id)
}

// --- backup / restore ---

// ExportUser returns a user's full saved data (instances, credentials —
// including their real secret values, since the user already owns them —
// layout, and share settings) for download as a backup file.
func (m *Manager) ExportUser(user string) settings.UserData {
	return m.store.ExportUser(user)
}

// ImportUser overwrites a user's saved data from a previously exported
// backup and re-spawns/re-resolves every instance it contains, live —
// no restart needed.
func (m *Manager) ImportUser(user string, data settings.UserData) error {
	// Stop whatever this user currently has running before replacing their
	// data, so a restore can't leave an orphaned collector goroutine from
	// an instance id that no longer exists after the import.
	m.mu.Lock()
	for key, entry := range m.instances {
		if entry.owner == user {
			delete(m.instances, key)
			delete(m.instanceState, key)
			m.sched.StopOne(key)
		}
	}
	m.mu.Unlock()

	if err := m.store.ImportUser(user, data); err != nil {
		return err
	}
	m.loadUserInstances(user)
	return nil
}

// --- metrics scoping ---

// Metrics returns the live snapshot values a given user is allowed to see:
// every active global widget, plus that user's own instances (exposed
// under their short instance id, not the internal namespaced key).
func (m *Manager) Metrics(user string) map[string]any {
	all := m.sched.Snapshot.All()
	out := make(map[string]any, len(all))
	for _, id := range m.globalOrder {
		if v, ok := all[id]; ok {
			out[id] = v
		}
	}
	data := m.store.User(user)
	for id := range data.Instances {
		if v, ok := all[instanceKey(user, id)]; ok {
			out[id] = v
		}
	}
	return out
}

// PublicRefs returns the set of refs a user has opted into showing on
// their public share link.
func (m *Manager) PublicRefs(user string) map[string]bool {
	return m.store.User(user).PublicRefs
}

// SetPublicRef toggles whether one widget appears on a user's public share
// link, independent of that widget's private-dashboard position.
func (m *Manager) SetPublicRef(user, ref string, public bool) error {
	return m.store.SetPublicRef(user, ref, public)
}

// PublicMetrics returns the live snapshot values a share-link viewer may
// see: only the widgets the user has explicitly marked public.
func (m *Manager) PublicMetrics(user string) map[string]any {
	all := m.sched.Snapshot.All()
	out := make(map[string]any, 0)
	for ref := range m.PublicRefs(user) {
		switch {
		case strings.HasPrefix(ref, "builtin:"):
			id := ref[len("builtin:"):]
			if v, ok := all[id]; ok {
				out[id] = v
			}
		case strings.HasPrefix(ref, "instance:"):
			id := ref[len("instance:"):]
			if v, ok := all[instanceKey(user, id)]; ok {
				out[id] = v
			}
		}
	}
	return out
}

// --- dashboard layout ---

func (m *Manager) GetLayout(user string) []settings.LayoutItem {
	return m.store.User(user).Layout
}

func (m *Manager) SetLayout(user string, layout []settings.LayoutItem) error {
	return m.store.SetLayout(user, layout)
}

// --- public share links ---

func (m *Manager) EnsureShareToken(user string) (string, error) {
	return m.store.EnsureShareToken(user)
}
func (m *Manager) RegenerateShareToken(user string) (string, error) {
	return m.store.RegenerateShareToken(user)
}
func (m *Manager) SetSharePublic(user string, public bool) error {
	return m.store.SetSharePublic(user, public)
}
func (m *Manager) UserByShareToken(token string) (string, bool, bool) {
	return m.store.UserByShareToken(token)
}

// redetectLoop periodically re-runs Detect for widgets (global or
// per-user instances) that declare their availability can change at
// runtime (plugin.Redetectable).
func (m *Manager) redetectLoop() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-t.C:
			for _, w := range plugin.All() {
				if r, ok := w.(plugin.Redetectable); ok && r.RedetectInterval() > 0 {
					m.resolveGlobal(w)
				}
			}
			m.mu.RLock()
			toCheck := make([]instanceEntry, 0, len(m.instances))
			for _, e := range m.instances {
				if r, ok := e.widget.(plugin.Redetectable); ok && r.RedetectInterval() > 0 {
					toCheck = append(toCheck, e)
				}
			}
			m.mu.RUnlock()
			for _, e := range toCheck {
				m.resolveInstance(e.owner, e.id)
			}
		}
	}
}
