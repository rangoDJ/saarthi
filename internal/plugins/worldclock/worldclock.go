// Package worldclock is a configuration-only widget: the user supplies a
// list of IANA timezone names, and the frontend renders live-ticking clocks
// for each one. There's nothing to poll on the backend (the current time in
// a timezone needs no network call and is cheaper to compute client-side
// once per second than to have the server push it), so Collect just
// re-publishes the validated zone list for the frontend to read once.
package worldclock

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
)

const TypeID = "worldclock"

func init() {
	plugin.RegisterFactory(TypeID, "World Clock", func() plugin.Widget { return &Widget{} })
}

type Widget struct {
	id    string
	mu    sync.RWMutex
	zones []string
}

func (w *Widget) SetID(id string) { w.id = id }

func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "World Clock" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (*Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{
			Key: "zones", Label: "Timezones (comma-separated IANA names)",
			Type: plugin.FieldText, Required: true,
			Placeholder: "America/New_York,Europe/London,Asia/Tokyo",
		},
	}
}

func (w *Widget) ApplySettings(values map[string]string) error {
	raw := strings.TrimSpace(values["zones"])
	if raw == "" {
		w.mu.Lock()
		w.zones = nil
		w.mu.Unlock()
		return nil
	}
	var zones []string
	for _, z := range strings.Split(raw, ",") {
		z = strings.TrimSpace(z)
		if z == "" {
			continue
		}
		if _, err := time.LoadLocation(z); err != nil {
			return fmt.Errorf("invalid timezone %q: %w", z, err)
		}
		zones = append(zones, z)
	}
	if len(zones) == 0 {
		return fmt.Errorf("at least one valid timezone is required")
	}
	w.mu.Lock()
	w.zones = zones
	w.mu.Unlock()
	return nil
}

func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if len(w.zones) == 0 {
		return false, "not configured"
	}
	return true, ""
}

func (*Widget) Interval() time.Duration { return time.Minute }

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	w.mu.RLock()
	zones := append([]string(nil), w.zones...)
	w.mu.RUnlock()
	return json.Marshal(map[string]any{"zones": zones})
}
