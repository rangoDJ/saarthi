// Package nextcloud reports server stats from a self-hosted Nextcloud
// instance via its built-in "serverinfo" app's OCS endpoint
// (/ocs/v2.php/apps/serverinfo/api/v1/info). That app ships with Nextcloud
// by default but must be enabled by an admin
// (occ app:enable serverinfo), and the endpoint requires HTTP basic auth —
// an app password (Settings > Security > "Create new app password"),
// never the user's real account password.
package nextcloud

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

const TypeID = "nextcloud"

func init() {
	plugin.RegisterFactory(TypeID, "Nextcloud", func() plugin.Widget {
		return &Widget{client: &http.Client{Timeout: 10 * time.Second}}
	})
}

type Widget struct {
	id       string
	mu       sync.RWMutex
	baseURL  string
	username string
	password string // an app password, not the account password
	// Always non-nil — see traefik.Widget's client field comment for why
	// this can't be lazily initialized inside ApplySettings.
	client *http.Client
}

func (w *Widget) SetID(id string)         { w.id = id }
func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "Nextcloud" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (*Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{Key: "base_url", Label: "Base URL", Type: plugin.FieldURL, Required: true, Placeholder: "http://nextcloud"},
		{Key: "username", Label: "Admin username", Type: plugin.FieldText, Required: true},
		{Key: "app_password", Label: "App password", Type: plugin.FieldSecret, Required: true},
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
	w.username = values["username"]
	w.password = values["app_password"]
	w.mu.Unlock()
	return nil
}

func (w *Widget) request(ctx context.Context) (*http.Response, error) {
	w.mu.RLock()
	base, user, pass, client := w.baseURL, w.username, w.password, w.client
	w.mu.RUnlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		base+"/ocs/v2.php/apps/serverinfo/api/v1/info?format=json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("OCS-APIREQUEST", "true")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(user, pass)
	return client.Do(req)
}

func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	w.mu.RLock()
	base := w.baseURL
	w.mu.RUnlock()
	if base == "" {
		return false, "not configured"
	}
	res, err := w.request(ctx)
	if err != nil {
		return false, "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("unreachable or unauthorized: HTTP %d (is the serverinfo app enabled?)", res.StatusCode)
	}
	return true, ""
}

func (*Widget) RedetectInterval() time.Duration { return 30 * time.Second }
func (*Widget) Interval() time.Duration         { return 5 * time.Minute }

type ocsResponse struct {
	OCS struct {
		Data struct {
			Nextcloud struct {
				System struct {
					CPULoad   []float64 `json:"cpuload"`
					MemTotal  float64   `json:"mem_total"`
					MemFree   float64   `json:"mem_free"`
					FreeSpace float64   `json:"freespace"`
				} `json:"system"`
				Storage struct {
					NumUsers int64 `json:"num_users"`
					NumFiles int64 `json:"num_files"`
				} `json:"storage"`
			} `json:"nextcloud"`
			ActiveUsers struct {
				Last5Minutes int64 `json:"last5minutes"`
				Last1Hour    int64 `json:"last1hour"`
				Last24Hours  int64 `json:"last24hours"`
			} `json:"activeUsers"`
		} `json:"data"`
	} `json:"ocs"`
}

type sample struct {
	Users          int64   `json:"users"`
	Files          int64   `json:"files"`
	ActiveLast5Min int64   `json:"active_last_5min"`
	ActiveLast24h  int64   `json:"active_last_24h"`
	FreeSpaceGB    float64 `json:"free_space_gb"`
	MemUsedPct     float64 `json:"mem_used_pct"`
	CPULoad1       float64 `json:"cpu_load_1"`
}

const kb = 1024.0

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	res, err := w.request(ctx)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	var body ocsResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	sys := body.OCS.Data.Nextcloud.System
	storage := body.OCS.Data.Nextcloud.Storage
	active := body.OCS.Data.ActiveUsers

	s := sample{
		Users:          storage.NumUsers,
		Files:          storage.NumFiles,
		ActiveLast5Min: active.Last5Minutes,
		ActiveLast24h:  active.Last24Hours,
		FreeSpaceGB:    sys.FreeSpace / kb / kb / kb,
	}
	if sys.MemTotal > 0 {
		s.MemUsedPct = (sys.MemTotal - sys.MemFree) / sys.MemTotal * 100
	}
	if len(sys.CPULoad) > 0 {
		s.CPULoad1 = sys.CPULoad[0]
	}
	return json.Marshal(s)
}
