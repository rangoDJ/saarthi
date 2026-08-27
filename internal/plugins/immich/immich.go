// Package immich reports library size and storage usage from a self-hosted
// Immich (https://immich.app) photo/video backup server, via its REST API.
//
// Immich's API has changed field/endpoint names across versions in the
// past; this plugin degrades gracefully (best-effort field extraction, no
// hard failure) rather than breaking outright against a version skew — if
// Immich renames something again, the widget shows partial data instead of
// erroring out.
package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
)

const TypeID = "immich"

func init() {
	plugin.RegisterFactory(TypeID, "Immich", func() plugin.Widget {
		return &Widget{client: &http.Client{Timeout: 10 * time.Second}}
	})
}

type Widget struct {
	id      string
	mu      sync.RWMutex
	baseURL string
	apiKey  string
	// Always non-nil — see traefik.Widget's client field comment for why
	// this can't be lazily initialized inside ApplySettings.
	client *http.Client
}

func (w *Widget) SetID(id string)         { w.id = id }
func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "Immich" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (*Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{Key: "base_url", Label: "Base URL", Type: plugin.FieldURL, Required: true, Placeholder: "http://immich:2283"},
		{Key: "api_key", Label: "API key", Type: plugin.FieldSecret, Required: true},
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
	req.Header.Set("x-api-key", key)
	req.Header.Set("Accept", "application/json")
	return client.Do(req)
}

func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	w.mu.RLock()
	base := w.baseURL
	w.mu.RUnlock()
	if base == "" {
		return false, "not configured"
	}
	res, err := w.get(ctx, "/api/server/ping")
	if err != nil {
		return false, "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("unreachable: HTTP %d from /api/server/ping", res.StatusCode)
	}
	return true, ""
}

func (*Widget) RedetectInterval() time.Duration { return 30 * time.Second }
func (*Widget) Interval() time.Duration         { return 5 * time.Minute }

type statisticsResponse struct {
	Photos int64 `json:"photos"`
	Videos int64 `json:"videos"`
	Usage  int64 `json:"usage"`
}

type storageResponse struct {
	DiskUseRaw          int64   `json:"diskUseRaw"`
	DiskSizeRaw         int64   `json:"diskSizeRaw"`
	DiskAvailableRaw    int64   `json:"diskAvailableRaw"`
	DiskUsagePercentage float64 `json:"diskUsagePercentage"`
}

type sample struct {
	Photos      int64   `json:"photos"`
	Videos      int64   `json:"videos"`
	UsageGB     float64 `json:"usage_gb"`
	DiskUsedGB  float64 `json:"disk_used_gb"`
	DiskTotalGB float64 `json:"disk_total_gb"`
	DiskUsedPct float64 `json:"disk_used_pct"`
}

const gb = 1024 * 1024 * 1024

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	s := sample{}

	if res, err := w.get(ctx, "/api/server/statistics"); err == nil {
		defer res.Body.Close()
		var stats statisticsResponse
		if json.NewDecoder(res.Body).Decode(&stats) == nil {
			s.Photos, s.Videos, s.UsageGB = stats.Photos, stats.Videos, float64(stats.Usage)/gb
		}
	}
	if res, err := w.get(ctx, "/api/server/storage"); err == nil {
		defer res.Body.Close()
		var storage storageResponse
		if json.NewDecoder(res.Body).Decode(&storage) == nil {
			s.DiskUsedGB = float64(storage.DiskUseRaw) / gb
			s.DiskTotalGB = float64(storage.DiskSizeRaw) / gb
			s.DiskUsedPct = storage.DiskUsagePercentage
		}
	}

	return json.Marshal(s)
}
