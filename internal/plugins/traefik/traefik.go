// Package traefik is an external-service widget for a Traefik reverse
// proxy (the kind commonly paired with Pangolin as the tunnel/entry point
// in a homelab). It reports router/service/entrypoint counts from Traefik's
// own API, plus request-volume and status-code stats sourced from Traefik's
// built-in Prometheus /metrics endpoint.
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
	"net/http"
	"net/url"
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
	}
}

func (w *Widget) ApplySettings(values map[string]string) error {
	base := strings.TrimSuffix(strings.TrimSpace(values["base_url"]), "/")
	if base != "" {
		if _, err := url.Parse(base); err != nil {
			return fmt.Errorf("invalid base_url: %w", err)
		}
	}
	w.mu.Lock()
	w.baseURL = base
	w.apiKey = values["api_key"]
	w.mu.Unlock()
	return nil
}

func (w *Widget) get(ctx context.Context, path string) (*http.Response, error) {
	w.mu.RLock()
	base, key, client := w.baseURL, w.apiKey, w.client
	w.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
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

type sample struct {
	Routers        int                `json:"routers"`
	Services       int                `json:"services"`
	RequestsTotal  float64            `json:"requests_total"`
	RequestsByCode map[string]float64 `json:"requests_by_code"`
	Error          string             `json:"error,omitempty"`
}

// Collect gathers the router/service overview and, best-effort, the
// Prometheus request-count metrics. Metrics being unavailable (not every
// Traefik install has them enabled) degrades to just the overview counts
// rather than failing the whole widget.
func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	s := sample{RequestsByCode: map[string]float64{}}

	if res, err := w.get(ctx, "/api/overview"); err == nil {
		defer res.Body.Close()
		var ov overview
		if json.NewDecoder(res.Body).Decode(&ov) == nil {
			s.Routers = ov.HTTP.Routers.Total
			s.Services = ov.HTTP.Services.Total
		}
	}

	if res, err := w.get(ctx, "/metrics"); err == nil {
		defer res.Body.Close()
		parseTraefikMetrics(res.Body, &s)
	} else {
		s.Error = "metrics endpoint unavailable: " + err.Error()
	}

	return json.Marshal(s)
}

// parseTraefikMetrics does a minimal line-scan over Traefik's Prometheus
// exposition text for traefik_entrypoint_requests_total, summing across
// entrypoints and by HTTP status code. A full Prometheus client library is
// unnecessary for reading a handful of known counter names.
func parseTraefikMetrics(body io.Reader, s *sample) {
	sc := bufio.NewScanner(body)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || !strings.HasPrefix(line, "traefik_entrypoint_requests_total") {
			continue
		}
		brace := strings.IndexByte(line, '{')
		space := strings.LastIndexByte(line, ' ')
		if brace < 0 || space < 0 || space < brace {
			continue
		}
		labels := line[brace+1 : strings.IndexByte(line, '}')]
		valueStr := strings.TrimSpace(line[space+1:])
		value, err := strconv.ParseFloat(valueStr, 64)
		if err != nil {
			continue
		}
		s.RequestsTotal += value
		code := labelValue(labels, "code")
		if code != "" {
			s.RequestsByCode[code] += value
		}
	}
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
