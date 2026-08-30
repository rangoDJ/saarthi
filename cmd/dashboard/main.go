// Command dashboard is the homelab stats dashboard server. It loads
// configuration, detects which optional plugins are usable on this host,
// starts the collection scheduler, and serves the HTTP API + frontend.
package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/rangoDJ/saarthi/internal/api"
	"github.com/rangoDJ/saarthi/internal/config"
	"github.com/rangoDJ/saarthi/internal/localauth"
	"github.com/rangoDJ/saarthi/internal/manager"
	"github.com/rangoDJ/saarthi/internal/scheduler"
	"github.com/rangoDJ/saarthi/internal/session"
	"github.com/rangoDJ/saarthi/internal/settings"

	// Blank-import every built-in/optional plugin package so its init()
	// self-registers into the plugin registry. This is what keeps the
	// binary a single static artifact instead of requiring runtime dynamic
	// loading: adding a plugin means adding an import line here and
	// rebuilding.
	_ "github.com/rangoDJ/saarthi/internal/plugins/cpu"
	_ "github.com/rangoDJ/saarthi/internal/plugins/crypto"
	_ "github.com/rangoDJ/saarthi/internal/plugins/immich"
	_ "github.com/rangoDJ/saarthi/internal/plugins/mem"
	_ "github.com/rangoDJ/saarthi/internal/plugins/net"
	_ "github.com/rangoDJ/saarthi/internal/plugins/nextcloud"
	_ "github.com/rangoDJ/saarthi/internal/plugins/stocks"
	_ "github.com/rangoDJ/saarthi/internal/plugins/traefik"
	_ "github.com/rangoDJ/saarthi/internal/plugins/weather"
	_ "github.com/rangoDJ/saarthi/internal/plugins/worldclock"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: parseLevel(cfg.LogLevel)}))
	slog.SetDefault(log)

	if cfg.DangerousExposure() {
		log.Warn("DANGEROUS_EXPOSURE: listening on all interfaces with no DASHBOARD_TOKEN or DASHBOARD_ALLOWED_HOSTS set — all mutating routes are disabled")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := settings.Open(cfg.SettingsDir)
	if err != nil {
		return fmt.Errorf("loading settings store: %w", err)
	}

	accounts, err := localauth.Open(cfg.AccountsPath)
	if err != nil {
		return fmt.Errorf("loading accounts store: %w", err)
	}
	sessions := session.New(ctx)

	sched := scheduler.New(log)
	mgr := manager.New(ctx, log, cfg.Plugin, store, sched)
	mgr.InitAll()

	webDir := findWebDir()
	tmpl, err := loadTemplate(webDir)
	if err != nil {
		log.Warn("template load failed, index page will 500", "error", err)
	}
	staticDir := ""
	if webDir != "" {
		staticDir = filepath.Join(webDir, "static")
	}

	srv := api.NewServer(cfg, log, sched, mgr, accounts, sessions, tmpl, staticDir)

	addr := fmt.Sprintf("%s:%d", cfg.ListenHost, cfg.ListenPort)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		return err
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return httpSrv.Shutdown(shutdownCtx)
}

func parseLevel(s string) slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(s)); err != nil {
		return slog.LevelInfo
	}
	return l
}

// findWebDir locates the web/ assets directory relative to the executable
// (for Docker: baked in next to the binary) or the working directory (for
// `go run` during development).
func findWebDir() string {
	candidates := []string{"web", filepath.Join("..", "..", "web")}
	if exe, err := os.Executable(); err == nil {
		candidates = append([]string{filepath.Join(filepath.Dir(exe), "web")}, candidates...)
	}
	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(c, "templates", "index.html")); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func loadTemplate(webDir string) (*template.Template, error) {
	if webDir == "" {
		return nil, fmt.Errorf("web assets directory not found")
	}
	return template.ParseGlob(filepath.Join(webDir, "templates", "*.html"))
}
