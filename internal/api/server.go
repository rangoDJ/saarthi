// Package api wires the HTTP server: authenticated per-user routes (/,
// /settings, /api/metrics, /api/instances, /api/dashboard, /api/share),
// saarthi's own optional login system (/setup, /login, /signup, /logout —
// see authflow.go), public read-only share routes (/share/{token}), and
// the security middleware chain (host allowlist, CSRF-style header check,
// token auth, response hardening, gzip). Identity resolution prefers a
// forward-auth header (an SSO proxy in front of the app) and falls back to
// the local login system's session cookie — see authflow.go.
package api

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/config"
	"github.com/rangoDJ/saarthi/internal/localauth"
	"github.com/rangoDJ/saarthi/internal/manager"
	"github.com/rangoDJ/saarthi/internal/scheduler"
	"github.com/rangoDJ/saarthi/internal/session"
)

// Server holds everything the HTTP handlers need.
type Server struct {
	cfg       *config.Config
	log       *slog.Logger
	sched     *scheduler.Scheduler
	mgr       *manager.Manager
	accounts  *localauth.Store
	sessions  *session.Store
	startedAt time.Time
	tmpl      *template.Template

	mux *http.ServeMux
}

func NewServer(cfg *config.Config, log *slog.Logger, sched *scheduler.Scheduler, mgr *manager.Manager, accounts *localauth.Store, sessions *session.Store, tmpl *template.Template, staticDir string) *Server {
	s := &Server{
		cfg:       cfg,
		log:       log,
		sched:     sched,
		mgr:       mgr,
		accounts:  accounts,
		sessions:  sessions,
		startedAt: time.Now(),
		tmpl:      tmpl,
		mux:       http.NewServeMux(),
	}
	s.routes(staticDir)
	return s
}

func (s *Server) Handler() http.Handler {
	return chain(s.mux, requestLogger(s.log), securityHeaders, hostGuard(s.cfg))
}

// apiGet gates a read-only JSON endpoint behind identity resolution, then
// gzips the response.
func (s *Server) apiGet(fn http.HandlerFunc) http.Handler {
	return s.requireAuthAPI(gzipCompress(fn).ServeHTTP)
}

// apiMutate gates a state-changing JSON endpoint behind identity
// resolution and the CSRF/token/DANGEROUS_EXPOSURE mutation guard.
func (s *Server) apiMutate(fn http.HandlerFunc) http.Handler {
	return s.requireAuthAPI(mutationGuard(s.cfg)(fn).ServeHTTP)
}

func (s *Server) routes(staticDir string) {
	// Public, unauthenticated.
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /share/{token}", s.handleSharePage)
	s.mux.Handle("GET /api/public/{token}/plugins", gzipCompress(http.HandlerFunc(s.handlePublicPlugins)))
	s.mux.Handle("GET /api/public/{token}/metrics", gzipCompress(http.HandlerFunc(s.handlePublicMetrics)))
	if staticDir != "" {
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir))))
	}

	// saarthi's own login system — see authflow.go.
	s.mux.HandleFunc("GET /setup", s.handleSetupPage)
	s.mux.HandleFunc("POST /setup", s.handleSetupSubmit)
	s.mux.HandleFunc("GET /login", s.handleLoginPage)
	s.mux.HandleFunc("POST /login", s.handleLoginSubmit)
	s.mux.HandleFunc("GET /signup", s.handleSignupPage)
	s.mux.HandleFunc("POST /signup", s.handleSignupSubmit)
	s.mux.HandleFunc("POST /logout", s.handleLogout)

	// Authenticated, per-user.
	s.mux.Handle("GET /{$}", s.requireAuthPage(s.handleIndex))
	s.mux.Handle("GET /settings", s.requireAuthPage(s.handleSettingsPage))
	s.mux.Handle("GET /api/me", s.apiGet(s.handleMe))
	s.mux.Handle("GET /api/auth-health", s.apiGet(s.handleAuthHealth))
	s.mux.Handle("GET /api/metrics", s.apiGet(s.handleMetrics))
	s.mux.Handle("GET /api/plugins", s.apiGet(s.handlePlugins))

	s.mux.Handle("GET /api/settings", s.apiGet(s.handleGlobalSettingsList))
	s.mux.Handle("POST /api/settings/{id}", s.apiMutate(s.handleGlobalSettingsSave))

	s.mux.Handle("GET /api/credentials", s.apiGet(s.handleCredentialsList))
	s.mux.Handle("POST /api/credentials", s.apiMutate(s.handleCredentialCreate))
	s.mux.Handle("DELETE /api/credentials/{id}", s.apiMutate(s.handleCredentialDelete))

	s.mux.Handle("GET /api/instance-types", s.apiGet(s.handleInstanceTypes))
	s.mux.Handle("GET /api/plugins/weather/geocode", s.apiGet(s.handleWeatherGeocode))
	s.mux.Handle("GET /api/instances", s.apiGet(s.handleInstancesList))
	s.mux.Handle("POST /api/instances", s.apiMutate(s.handleInstanceCreate))
	s.mux.Handle("POST /api/instances/{id}", s.apiMutate(s.handleInstanceUpdate))
	s.mux.Handle("POST /api/instances/test", s.apiMutate(s.handleInstanceTest))
	s.mux.Handle("DELETE /api/instances/{id}", s.apiMutate(s.handleInstanceDelete))

	s.mux.Handle("GET /api/dashboard", s.apiGet(s.handleDashboardGet))
	s.mux.Handle("POST /api/dashboard", s.apiMutate(s.handleDashboardSave))
	s.mux.Handle("POST /api/visibility", s.apiMutate(s.handleVisibilitySave))

	s.mux.Handle("GET /api/share", s.apiGet(s.handleShareGet))
	s.mux.Handle("POST /api/share", s.apiMutate(s.handleShareSave))

	s.mux.Handle("GET /api/backup", s.requireAuthAPI(s.handleBackup))
	s.mux.Handle("POST /api/restore", s.apiMutate(s.handleRestore))
	s.mux.Handle("GET /api/export/metrics.csv", s.requireAuthAPI(s.handleExportMetrics))
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.renderPage(w, "index.html", nil)
}

func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	s.renderPage(w, "settings.html", nil)
}

func (s *Server) handleSharePage(w http.ResponseWriter, r *http.Request) {
	s.renderPage(w, "share.html", nil)
}

func (s *Server) renderPage(w http.ResponseWriter, name string, data map[string]any) {
	if s.tmpl == nil {
		http.Error(w, "template not loaded", http.StatusInternalServerError)
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	if _, ok := data["Token"]; !ok {
		data["Token"] = s.cfg.AuthToken
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		s.log.Error("template render failed", "template", name, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"uptime_sec": int(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	meta := auth.MetaFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"user":         user,
		"display_name": meta.DisplayName,
		"email":        meta.Email,
		"is_admin":     meta.IsAdmin,
		// auth_source is "header" (forward-auth proxy) or "session" (local
		// login) — surfaced so Settings can show which path is actually
		// authenticating the current request, useful when both are
		// technically reachable.
		"auth_source": meta.Source,
	})
}

// handleMetrics returns the latest snapshot values this user may see:
// every active global (host-wide) widget plus their own plugin instances.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, s.mgr.Metrics(user))
}

type pluginEntry struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // frontend widget-type key: builtin id, or the plugin type for instances
	Name     string `json:"name"`
	Category string `json:"category"`
	Kind     string `json:"kind"` // "builtin" or "instance"
	Active   bool   `json:"active"`
	Reason   string `json:"reason,omitempty"`
}

// handlePlugins reports every widget this user's dashboard can include:
// active global widgets plus their own plugin instances (active or not, so
// the "add to dashboard" UI can show inactive-but-configured ones too).
func (s *Server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	out := make([]pluginEntry, 0)
	for _, st := range s.mgr.GlobalStates() {
		out = append(out, pluginEntry{
			ID: st.Widget.ID(), Type: st.Widget.ID(), Name: st.Widget.Name(), Category: string(st.Widget.Category()),
			Kind: "builtin", Active: st.Active, Reason: st.Reason,
		})
	}
	for _, inst := range s.mgr.ListInstances(user) {
		out = append(out, pluginEntry{
			ID: inst.ID, Type: inst.Plugin, Name: displayName(inst), Category: "optional",
			Kind: "instance", Active: inst.Active, Reason: inst.Reason,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": out})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
