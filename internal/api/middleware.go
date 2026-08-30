package api

import (
	"compress/gzip"
	"crypto/subtle"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/rangoDJ/saarthi/internal/config"
)

// requestLogger logs every request at Debug level (method, path, status,
// duration) — enable with DASHBOARD_LOG_LEVEL=DEBUG for verbose console
// output while diagnosing an issue; silent at the default Info level.
func requestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			log.Debug("request", "method", r.Method, "path", r.URL.Path,
				"status", sw.status, "duration", time.Since(start), "remote", r.RemoteAddr)
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// hostGuard rejects requests whose Host header isn't in the configured
// allowlist, protecting against DNS-rebinding attacks. An empty allowlist
// (both maps) means "allow any", matching the original back-compat default.
func hostGuard(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if len(cfg.AllowedHosts) == 0 && len(cfg.AllowedNetworks) == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			host = strings.ToLower(host)

			if _, ok := cfg.AllowedHosts[host]; ok {
				next.ServeHTTP(w, r)
				return
			}
			if ip := net.ParseIP(host); ip != nil {
				for _, cidr := range cfg.AllowedNetworks {
					_, network, err := net.ParseCIDR(cidr)
					if err == nil && network.Contains(ip) {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			http.Error(w, "forbidden host", http.StatusForbidden)
		})
	}
}

// mutationGuard is applied only to state-changing routes. It requires the
// custom X-Requested-With header (relies on the browser same-origin policy:
// a cross-origin page can't set custom headers without a CORS preflight this
// server never grants), and — if DASHBOARD_TOKEN is configured — a matching
// X-Dashboard-Token header. If cfg.DangerousExposure() is true, every
// mutating request is refused outright: this is a deliberate anti-footgun
// for deployments bound to 0.0.0.0 with no token and no host allowlist.
func mutationGuard(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cfg.DangerousExposure() {
				http.Error(w, "mutating routes disabled: server is bound to all interfaces with no DASHBOARD_TOKEN or DASHBOARD_ALLOWED_HOSTS configured", http.StatusForbidden)
				return
			}
			if r.Header.Get("X-Requested-With") != "MyDashboard" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if cfg.AuthToken != "" && !constantTimeEqual(r.Header.Get("X-Dashboard-Token"), cfg.AuthToken) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// securityHeaders sets the same hardening headers as the original
// implementation: a same-origin-only CSP (no external CDNs, no inline
// scripts), clickjacking/MIME-sniffing protections, and a conservative
// referrer policy.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:")
		next.ServeHTTP(w, r)
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz io.Writer
}

func (g gzipResponseWriter) Write(b []byte) (int, error) { return g.gz.Write(b) }

// gzipCompress transparently gzips JSON/text responses when the client
// supports it, mirroring the original's bandwidth-saving behavior for the
// polling-heavy /api/* endpoints.
func gzipCompress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		next.ServeHTTP(gzipResponseWriter{ResponseWriter: w, gz: gz}, r)
	})
}

// constantTimeEqual compares a bearer-token-style secret without leaking
// how many leading characters matched via response timing.
func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
