// Package traefik is an external-service widget for a Traefik reverse
// proxy (the kind commonly paired with Pangolin as the tunnel/entry point
// in a homelab). It reports router/service/entrypoint counts and health
// from Traefik's own API, plus request-volume, latency, and status-code
// stats sourced from Traefik's built-in Prometheus /metrics endpoint.
//
// Request-log-derived stats are deliberately read from /metrics rather than
// by tailing Traefik's access log file: it needs no bind-mounted log file
// or path convention to agree on, it's already aggregated (no log-parsing
// state machine to get wrong), and it's one config toggle for the user to
// enable in their existing Traefik install
// (https://doc.traefik.io/traefik/observability/metrics/prometheus/).
package traefik

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
)

// TypeID is the plugin-type slug users instantiate this widget under; each
// instance gets its own generated widget ID (see internal/manager).
const TypeID = "traefik"

func init() {
	plugin.RegisterFactory(TypeID, "Traefik", func() plugin.Widget {
		return &Widget{client: &http.Client{Timeout: 10 * time.Second}}
	})
}

type Widget struct {
	id      string
	mu      sync.RWMutex
	baseURL string
	apiKey  string // sent as Authorization: Bearer, if the instance sits behind an auth-forwarding proxy (e.g. Pangolin)

	// metricsPath/metricsAPIKey let a deployment that protects /metrics
	// differently from the rest of the API (e.g. via a separate Traefik
	// middleware) point this widget at a different path and/or bearer
	// token instead of reusing apiKey. Both are optional; empty means
	// "same as the main API" (metricsPath defaults to "/metrics").
	metricsPath   string
	metricsAPIKey string

	// Always non-nil (set at construction, not lazily in ApplySettings): if
	// ApplySettings ever returns early on invalid input, a widget loaded
	// from disk at startup still gets Detect()/Collect() called on it
	// regardless (see manager.spawnInstance), and a nil client there would
	// panic in a background goroutine and crash the whole process.
	client *http.Client
}

// SetID is called once by the manager right after NewInstance, before any
// other method, so the widget knows its own per-instance registry key.
func (w *Widget) SetID(id string) { w.id = id }

func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "Traefik" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (w *Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{Key: "base_url", Label: "Base URL", Type: plugin.FieldURL, Required: true, Placeholder: "http://traefik:8080"},
		{Key: "api_key", Label: "API / Bearer token (optional)", Type: plugin.FieldSecret, Required: false},
		{Key: "metrics_path", Label: "Metrics endpoint path (optional)", Type: plugin.FieldText, Required: false, Placeholder: "/metrics"},
		{Key: "metrics_api_key", Label: "Metrics bearer token, if different (optional)", Type: plugin.FieldSecret, Required: false},
	}
}

func (w *Widget) ApplySettings(values map[string]string) error {
	base := strings.TrimSuffix(strings.TrimSpace(values["base_url"]), "/")
	if base != "" {
		if _, err := url.Parse(base); err != nil {
			return fmt.Errorf("invalid base_url: %w", err)
		}
	}
	metricsPath := strings.TrimSpace(values["metrics_path"])
	if metricsPath == "" {
		metricsPath = "/metrics"
	} else if !strings.HasPrefix(metricsPath, "/") {
		metricsPath = "/" + metricsPath
	}

	w.mu.Lock()
	w.baseURL = base
	w.apiKey = values["api_key"]
	w.metricsPath = metricsPath
	w.metricsAPIKey = values["metrics_api_key"]
	w.mu.Unlock()
	return nil
}

func (w *Widget) get(ctx context.Context, path string) (*http.Response, error) {
	w.mu.RLock()
	base, key, client := w.baseURL, w.apiKey, w.client
	w.mu.RUnlock()
	return w.doGet(ctx, client, base+path, key)
}

func (w *Widget) getMetrics(ctx context.Context) (*http.Response, error) {
	w.mu.RLock()
	base, key, path, metricsKey, client := w.baseURL, w.apiKey, w.metricsPath, w.metricsAPIKey, w.client
	w.mu.RUnlock()
	if metricsKey != "" {
		key = metricsKey
	}
	if path == "" {
		path = "/metrics"
	}
	return w.doGet(ctx, client, base+path, key)
}

func (w *Widget) doGet(ctx context.Context, client *http.Client, fullURL, bearer string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return client.Do(req)
}

// Detect pings the Traefik API's overview endpoint. It only runs once a
// base_url has been configured — plugin.RequiresConfiguration gates that.
func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	w.mu.RLock()
	base := w.baseURL
	w.mu.RUnlock()
	if base == "" {
		return false, "not configured"
	}
	res, err := w.get(ctx, "/api/overview")
	if err != nil {
		return false, "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("unreachable: HTTP %d from /api/overview", res.StatusCode)
	}
	return true, ""
}

func (*Widget) RedetectInterval() time.Duration { return 30 * time.Second }

func (*Widget) Interval() time.Duration { return 10 * time.Second }

type overview struct {
	HTTP struct {
		Routers struct {
			Total int `json:"total"`
		} `json:"routers"`
		Services struct {
			Total int `json:"total"`
		} `json:"services"`
	} `json:"http"`
}

// apiService is the subset of Traefik's GET /api/http/services response we
// read. serverStatus maps each backend server URL to "UP"/"DOWN" — it's
// part of the same data Traefik's own dashboard uses for its health
// indicators, so an installation without any unhealthy servers simply
// reports every value as "UP" (never an empty map on a working instance).
type apiService struct {
	ServerStatus map[string]string `json:"serverStatus"`
}

// apiMiddleware is the subset of Traefik's GET /api/http/middlewares
// response we read, for a quick "what's configured" inventory.
type apiMiddleware struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type middlewareInfo struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type sample struct {
	Routers      int `json:"routers"`
	Services     int `json:"services"`
	ServicesUp   int `json:"services_up"`
	ServicesDown int `json:"services_down"`

	RequestsTotal        float64            `json:"requests_total"`
	RequestsByCode       map[string]float64 `json:"requests_by_code"`
	RequestsByRouter     map[string]float64 `json:"requests_by_router"`
	RequestsByEntrypoint map[string]float64 `json:"requests_by_entrypoint"`
	ErrorRatePct         float64            `json:"error_rate_pct"`

	// Latency*Ms are approximate percentiles (nearest histogram bucket
	// boundary reached, not linearly interpolated) computed from Traefik's
	// traefik_entrypoint_request_duration_seconds histogram, aggregated
	// across every entrypoint/status code — a coarse "how does this proxy
	// feel overall" number, not a precise per-route SLO measurement.
	LatencyP50Ms float64 `json:"latency_p50_ms"`
	LatencyP95Ms float64 `json:"latency_p95_ms"`
	LatencyP99Ms float64 `json:"latency_p99_ms"`

	Middlewares []middlewareInfo `json:"middlewares"`

	Error string `json:"error,omitempty"`
}

// Collect gathers the router/service overview, service health, middleware
// inventory, and — best-effort — the Prometheus request/latency metrics.
// Metrics being unavailable (not every Traefik install has them enabled)
// degrades to just the overview counts rather than failing the whole
// widget; likewise an API call any single one of these depends on failing
// just leaves that section at its zero value instead of failing Collect.
func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	s := sample{
		RequestsByCode:       map[string]float64{},
		RequestsByRouter:     map[string]float64{},
		RequestsByEntrypoint: map[string]float64{},
	}

	if res, err := w.get(ctx, "/api/overview"); err == nil {
		defer res.Body.Close()
		var ov overview
		if json.NewDecoder(res.Body).Decode(&ov) == nil {
			s.Routers = ov.HTTP.Routers.Total
			s.Services = ov.HTTP.Services.Total
		}
	}

	if res, err := w.get(ctx, "/api/http/services"); err == nil {
		defer res.Body.Close()
		var services []apiService
		if json.NewDecoder(res.Body).Decode(&services) == nil {
			for _, svc := range services {
				for _, status := range svc.ServerStatus {
					if strings.EqualFold(status, "UP") {
						s.ServicesUp++
					} else {
						s.ServicesDown++
					}
				}
			}
		}
	}

	if res, err := w.get(ctx, "/api/http/middlewares"); err == nil {
		defer res.Body.Close()
		var mws []apiMiddleware
		if json.NewDecoder(res.Body).Decode(&mws) == nil {
			s.Middlewares = make([]middlewareInfo, 0, len(mws))
			for _, mw := range mws {
				s.Middlewares = append(s.Middlewares, middlewareInfo{Name: mw.Name, Type: mw.Type})
			}
		}
	}

	if res, err := w.getMetrics(ctx); err == nil {
		defer res.Body.Close()
		parseTraefikMetrics(res.Body, &s)
	} else {
		s.Error = "metrics endpoint unavailable: " + err.Error()
	}

	if s.RequestsTotal > 0 {
		var errCount float64
		for code, count := range s.RequestsByCode {
			if len(code) > 0 && (code[0] == '4' || code[0] == '5') {
				errCount += count
			}
		}
		s.ErrorRatePct = errCount / s.RequestsTotal * 100
	}

	return json.Marshal(s)
}

// histogram accumulates a Prometheus histogram's cumulative bucket counts,
// summed across every label combination (entrypoint, code, method, ...) —
// enough for an overall latency feel, not a per-label breakdown.
type histogram map[float64]float64

func (h histogram) add(le, count float64) { h[le] += count }

// quantile returns the smallest bucket boundary whose cumulative count
// covers q of all observations — a standard, cheap approximation of a
// Prometheus histogram quantile (real interpolation would need the raw
// bucket boundaries' exact semantics, which isn't worth the complexity for
// a glance-level widget stat).
func (h histogram) quantile(q float64) float64 {
	if len(h) == 0 {
		return 0
	}
	les := make([]float64, 0, len(h))
	for le := range h {
		les = append(les, le)
	}
	sort.Float64s(les)
	total := h[les[len(les)-1]]
	if total <= 0 {
		return 0
	}
	target := q * total
	for _, le := range les {
		if h[le] >= target {
			return le
		}
	}
	return les[len(les)-1]
}

// parseTraefikMetrics does a minimal line-scan over Traefik's Prometheus
// exposition text for the handful of counter/histogram series this widget
// cares about. A full Prometheus client library is unnecessary for reading
// a handful of known metric names.
func parseTraefikMetrics(body io.Reader, s *sample) {
	lat := histogram{}
	sc := bufio.NewScanner(body)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "traefik_entrypoint_requests_total"):
			labels, value, ok := parseMetricLine(line)
			if !ok {
				continue
			}
			s.RequestsTotal += value
			if code := labelValue(labels, "code"); code != "" {
				s.RequestsByCode[code] += value
			}
			if ep := labelValue(labels, "entrypoint"); ep != "" {
				s.RequestsByEntrypoint[ep] += value
			}
		case strings.HasPrefix(line, "traefik_router_requests_total"):
			labels, value, ok := parseMetricLine(line)
			if !ok {
				continue
			}
			if router := labelValue(labels, "router"); router != "" {
				s.RequestsByRouter[router] += value
			}
		case strings.HasPrefix(line, "traefik_entrypoint_request_duration_seconds_bucket"):
			labels, value, ok := parseMetricLine(line)
			if !ok {
				continue
			}
			leStr := labelValue(labels, "le")
			var le float64
			if leStr == "+Inf" {
				le = math.Inf(1)
			} else if v, err := strconv.ParseFloat(leStr, 64); err == nil {
				le = v
			} else {
				continue
			}
			lat.add(le, value)
		}
	}

	toMs := func(seconds float64) float64 {
		if math.IsInf(seconds, 1) {
			return 0
		}
		return seconds * 1000
	}
	s.LatencyP50Ms = toMs(lat.quantile(0.50))
	s.LatencyP95Ms = toMs(lat.quantile(0.95))
	s.LatencyP99Ms = toMs(lat.quantile(0.99))
}

// parseMetricLine splits one Prometheus exposition line into its label
// block and trailing numeric value, e.g.
// `traefik_router_requests_total{router="x@docker",code="200"} 42` ->
// (`router="x@docker",code="200"`, 42, true).
func parseMetricLine(line string) (labels string, value float64, ok bool) {
	brace := strings.IndexByte(line, '{')
	closeBrace := strings.IndexByte(line, '}')
	space := strings.LastIndexByte(line, ' ')
	if brace < 0 || closeBrace < 0 || space < 0 || space < closeBrace {
		return "", 0, false
	}
	valueStr := strings.TrimSpace(line[space+1:])
	v, err := strconv.ParseFloat(valueStr, 64)
	if err != nil {
		return "", 0, false
	}
	return line[brace+1 : closeBrace], v, true
}

func labelValue(labels, key string) string {
	for _, part := range strings.Split(labels, ",") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) == 2 && strings.TrimSpace(kv[0]) == key {
			return strings.Trim(strings.TrimSpace(kv[1]), `"`)
		}
	}
	return ""
}
