// Package weather reports current conditions for a user-chosen location via
// Open-Meteo (https://open-meteo.com), a free forecast API that needs no
// API key/account — chosen deliberately so enabling this widget doesn't
// require the user to go sign up for and manage yet another credential.
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
)

const TypeID = "weather"

func init() {
	plugin.RegisterFactory(TypeID, "Weather", func() plugin.Widget {
		return &Widget{client: &http.Client{Timeout: 5 * time.Second}}
	})
}

const (
	apiBase     = "https://api.open-meteo.com/v1/forecast"
	geocodeBase = "https://geocoding-api.open-meteo.com/v1/search"
)

// GeoResult is one city-search match.
type GeoResult struct {
	Name      string  `json:"name"`
	Country   string  `json:"country"`
	Admin1    string  `json:"admin1"` // state/region, when available
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type geocodeResponse struct {
	Results []struct {
		Name      string  `json:"name"`
		Country   string  `json:"country"`
		Admin1    string  `json:"admin1"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"results"`
}

// Geocode looks up candidate cities for a free-text query via Open-Meteo's
// geocoding API — the same no-API-key service the widget's forecast data
// comes from — so the "Add widget" UI can offer a city search instead of
// asking the user to already know their location's latitude/longitude.
func Geocode(ctx context.Context, client *http.Client, query string) ([]GeoResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("name", query)
	q.Set("count", "8")
	q.Set("language", "en")
	q.Set("format", "json")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geocodeBase+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from geocoding API", res.StatusCode)
	}

	var body geocodeResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]GeoResult, 0, len(body.Results))
	for _, r := range body.Results {
		out = append(out, GeoResult{
			Name: r.Name, Country: r.Country, Admin1: r.Admin1,
			Latitude: r.Latitude, Longitude: r.Longitude,
		})
	}
	return out, nil
}

type Widget struct {
	id    string
	mu    sync.RWMutex
	label string
	lat   float64
	lon   float64
	units string // "metric" or "imperial"
	// Always non-nil — see traefik.Widget's client field comment for why
	// this can't be lazily initialized inside ApplySettings.
	client *http.Client
}

func (w *Widget) SetID(id string) { w.id = id }

func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "Weather" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (*Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{Key: "label", Label: "Location name", Type: plugin.FieldText, Required: true, Placeholder: "Berlin"},
		{Key: "latitude", Label: "Latitude", Type: plugin.FieldText, Required: true, Placeholder: "52.52"},
		{Key: "longitude", Label: "Longitude", Type: plugin.FieldText, Required: true, Placeholder: "13.41"},
		{Key: "units", Label: "Units (metric or imperial)", Type: plugin.FieldText, Required: false, Placeholder: "metric"},
	}
}

func (w *Widget) ApplySettings(values map[string]string) error {
	latStr, lonStr := strings.TrimSpace(values["latitude"]), strings.TrimSpace(values["longitude"])
	var lat, lon float64
	var err error
	if latStr != "" {
		if lat, err = strconv.ParseFloat(latStr, 64); err != nil {
			return fmt.Errorf("invalid latitude: %w", err)
		}
		if lat < -90 || lat > 90 {
			return fmt.Errorf("latitude out of range")
		}
	}
	if lonStr != "" {
		if lon, err = strconv.ParseFloat(lonStr, 64); err != nil {
			return fmt.Errorf("invalid longitude: %w", err)
		}
		if lon < -180 || lon > 180 {
			return fmt.Errorf("longitude out of range")
		}
	}
	units := strings.ToLower(strings.TrimSpace(values["units"]))
	if units != "imperial" {
		units = "metric"
	}

	w.mu.Lock()
	w.label = strings.TrimSpace(values["label"])
	w.lat, w.lon, w.units = lat, lon, units
	w.mu.Unlock()
	return nil
}

func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	// No "not configured" zero-coordinate check here: latitude/longitude are
	// Required settings fields, so plugin.RequiresConfiguration already
	// gates an unset location before Detect is ever called (see
	// manager.resolveInstanceNow/TestInstance) — checking lat==0 && lon==0
	// here as well previously misreported a genuinely configured location
	// at 0°N/0°E ("Null Island") as unconfigured.
	w.mu.RLock()
	lat, lon, client := w.lat, w.lon, w.client
	w.mu.RUnlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, buildURL(lat, lon, w.tempUnit()), nil)
	if err != nil {
		return false, err.Error()
	}
	res, err := client.Do(req)
	if err != nil {
		return false, "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("unreachable: HTTP %d", res.StatusCode)
	}
	return true, ""
}

func (*Widget) RedetectInterval() time.Duration { return time.Minute }

func (*Widget) Interval() time.Duration { return 10 * time.Minute }

func (w *Widget) tempUnit() string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.units == "imperial" {
		return "fahrenheit"
	}
	return "celsius"
}

func buildURL(lat, lon float64, tempUnit string) string {
	q := url.Values{}
	q.Set("latitude", strconv.FormatFloat(lat, 'f', 4, 64))
	q.Set("longitude", strconv.FormatFloat(lon, 'f', 4, 64))
	q.Set("current", "temperature_2m,relative_humidity_2m,weather_code,wind_speed_10m")
	q.Set("temperature_unit", tempUnit)
	return apiBase + "?" + q.Encode()
}

type apiResponse struct {
	Current struct {
		Temperature2m      float64 `json:"temperature_2m"`
		RelativeHumidity2m float64 `json:"relative_humidity_2m"`
		WeatherCode        int     `json:"weather_code"`
		WindSpeed10m       float64 `json:"wind_speed_10m"`
	} `json:"current"`
}

type sample struct {
	Label     string  `json:"label"`
	TempC     float64 `json:"temp"`
	Unit      string  `json:"unit"`
	Humidity  float64 `json:"humidity_pct"`
	WindSpeed float64 `json:"wind_speed"`
	Condition string  `json:"condition"`
}

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	w.mu.RLock()
	label, lat, lon, client := w.label, w.lat, w.lon, w.client
	w.mu.RUnlock()

	unit := w.tempUnit()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, buildURL(lat, lon, unit), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	var body apiResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}

	unitSymbol := "°C"
	if unit == "fahrenheit" {
		unitSymbol = "°F"
	}

	s := sample{
		Label:     label,
		TempC:     body.Current.Temperature2m,
		Unit:      unitSymbol,
		Humidity:  body.Current.RelativeHumidity2m,
		WindSpeed: body.Current.WindSpeed10m,
		Condition: weatherCodeDescription(body.Current.WeatherCode),
	}
	return json.Marshal(s)
}

// weatherCodeDescription maps WMO weather interpretation codes (the scheme
// Open-Meteo uses) to a short human label.
// https://open-meteo.com/en/docs#weathervariables
func weatherCodeDescription(code int) string {
	switch {
	case code == 0:
		return "Clear sky"
	case code <= 3:
		return "Partly cloudy"
	case code == 45 || code == 48:
		return "Fog"
	case code >= 51 && code <= 57:
		return "Drizzle"
	case code >= 61 && code <= 67:
		return "Rain"
	case code >= 71 && code <= 77:
		return "Snow"
	case code >= 80 && code <= 82:
		return "Rain showers"
	case code >= 85 && code <= 86:
		return "Snow showers"
	case code >= 95:
		return "Thunderstorm"
	default:
		return "Unknown"
	}
}
