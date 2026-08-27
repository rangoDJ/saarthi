// Package api wires the HTTP server: authenticated per-user routes (/,
// /settings, /api/metrics, /api/instances, /api/dashboard, /api/share),
// public read-only share routes (/share/{token}), and the security
// middleware chain (host allowlist, CSRF-style header check, token auth,
// response hardening, gzip). User identity comes from a forward-auth
// header (see internal/auth) — this app has no login/password system of
// its own.
package api

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"time"

	"github.com/rangoDJ/saarthi/internal/auth"
	"github.com/rangoDJ/saarthi/internal/config"
	"github.com/rangoDJ/saarthi/internal/manager"
	"github.com/rangoDJ/saarthi/internal/scheduler"
)

// Server holds everything the HTTP handlers need.
type Server struct {
	cfg       *config.Config
	log       *slog.Logger
	sched     *scheduler.Scheduler
	mgr       *manager.Manager
	startedAt time.Time
	tmpl      *template.Template

	mux *http.ServeMux
}

func NewServer(cfg *config.Config, log *slog.Logger, sched *scheduler.Scheduler, mgr *manager.Manager, tmpl *template.Template, staticDir string) *Server {
	s := &Server{
		cfg:       cfg,
		log:       log,
		sched:     sched,
		mgr:       mgr,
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

// ensureUserLoaded wraps an already-auth'd handler, lazily loading the
// requesting user's saved plugin instances (from their own settings file)
// the first time they're seen this process run — see manager.EnsureUser.
func (s *Server) ensureUserLoaded(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, ok := auth.UserFromContext(r.Context()); ok {
			s.mgr.EnsureUser(user)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routes(staticDir string) {
	protect := func(h http.Handler) http.Handler {
		return auth.Middleware(auth.Config{HeaderName: s.cfg.AuthHeaderName, DevUser: s.cfg.AuthDevUser})(s.ensureUserLoaded(h))
	}
	mutate := mutationGuard(s.cfg)

	// Public, unauthenticated.
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /share/{token}", s.handleSharePage)
	s.mux.Handle("GET /api/public/{token}/plugins", gzipHandler(s.handlePublicPlugins))
	s.mux.Handle("GET /api/public/{token}/metrics", gzipHandler(s.handlePublicMetrics))
	if staticDir != "" {
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir))))
	}

	// Authenticated, per-user.
	s.mux.Handle("GET /{$}", protect(http.HandlerFunc(s.handleIndex)))
	s.mux.Handle("GET /settings", protect(http.HandlerFunc(s.handleSettingsPage)))
	s.mux.Handle("GET /api/me", protect(gzipHandler(s.handleMe)))
	s.mux.Handle("GET /api/metrics", protect(gzipHandler(s.handleMetrics)))
	s.mux.Handle("GET /api/plugins", protect(gzipHandler(s.handlePlugins)))

	s.mux.Handle("GET /api/settings", protect(gzipHandler(s.handleGlobalSettingsList)))
	s.mux.Handle("POST /api/settings/{id}", protect(mutate(http.HandlerFunc(s.handleGlobalSettingsSave))))

	s.mux.Handle("GET /api/credentials", protect(gzipHandler(s.handleCredentialsList)))
	s.mux.Handle("POST /api/credentials", protect(mutate(http.HandlerFunc(s.handleCredentialCreate))))
	s.mux.Handle("DELETE /api/credentials/{id}", protect(mutate(http.HandlerFunc(s.handleCredentialDelete))))

	s.mux.Handle("GET /api/instance-types", protect(gzipHandler(s.handleInstanceTypes)))
	s.mux.Handle("GET /api/instances", protect(gzipHandler(s.handleInstancesList)))
	s.mux.Handle("POST /api/instances", protect(mutate(http.HandlerFunc(s.handleInstanceCreate))))
	s.mux.Handle("POST /api/instances/{id}", protect(mutate(http.HandlerFunc(s.handleInstanceUpdate))))
	s.mux.Handle("DELETE /api/instances/{id}", protect(mutate(http.HandlerFunc(s.handleInstanceDelete))))

	s.mux.Handle("GET /api/dashboard", protect(gzipHandler(s.handleDashboardGet)))
	s.mux.Handle("POST /api/dashboard", protect(mutate(http.HandlerFunc(s.handleDashboardSave))))
	s.mux.Handle("POST /api/visibility", protect(mutate(http.HandlerFunc(s.handleVisibilitySave))))

	s.mux.Handle("GET /api/share", protect(gzipHandler(s.handleShareGet)))
	s.mux.Handle("POST /api/share", protect(mutate(http.HandlerFunc(s.handleShareSave))))

	s.mux.Handle("GET /api/backup", protect(http.HandlerFunc(s.handleBackup)))
	s.mux.Handle("POST /api/restore", protect(mutate(http.HandlerFunc(s.handleRestore))))
}

func gzipHandler(fn http.HandlerFunc) http.Handler {
	return gzipCompress(fn)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.renderPage(w, "index.html")
}

func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	s.renderPage(w, "settings.html")
}

func (s *Server) handleSharePage(w http.ResponseWriter, r *http.Request) {
	s.renderPage(w, "share.html")
}

func (s *Server) renderPage(w http.ResponseWriter, name string) {
	if s.tmpl == nil {
		http.Error(w, "template not loaded", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, map[string]any{"Token": s.cfg.AuthToken}); err != nil {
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
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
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
