// Package crypto is a cryptocurrency watchlist backed by the CoinGecko
// public API (https://www.coingecko.com/en/api), chosen because it needs
// no API key/account for this usage — the free /coins/markets endpoint
// already includes a built-in 7-day sparkline per coin, so one request
// covers the whole watchlist's price, 24h change, and mini-graph data.
//
// (An earlier version of this plugin scraped Google Finance instead. That
// was reverted: Google Finance's current page has no stable HTML markup
// for price data anymore — it's buried in obfuscated internal JSON that
// shifts across deployments — on top of scraping violating Google's ToS.
// CoinGecko's documented, versioned API has neither problem.)
package crypto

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

const TypeID = "crypto"

func init() {
	plugin.RegisterFactory(TypeID, "Crypto Tracker", func() plugin.Widget {
		return &Widget{client: &http.Client{Timeout: 8 * time.Second}}
	})
}

type Widget struct {
	id       string
	mu       sync.RWMutex
	coins    []string // CoinGecko coin ids, e.g. "bitcoin", "ethereum"
	currency string
	// Always non-nil — see traefik.Widget's client field comment for why
	// this can't be lazily initialized inside ApplySettings.
	client *http.Client
}

func (w *Widget) SetID(id string)         { w.id = id }
func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "Crypto Tracker" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (*Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{Key: "coins", Label: "Coins (CoinGecko ids, comma-separated)", Type: plugin.FieldText, Required: true, Placeholder: "bitcoin,ethereum,solana"},
		{Key: "currency", Label: "Currency", Type: plugin.FieldText, Required: false, Placeholder: "usd"},
	}
}

func (w *Widget) ApplySettings(values map[string]string) error {
	var coins []string
	for _, c := range strings.Split(values["coins"], ",") {
		c = strings.ToLower(strings.TrimSpace(c))
		if c != "" {
			coins = append(coins, c)
		}
	}
	if strings.TrimSpace(values["coins"]) != "" && len(coins) == 0 {
		return fmt.Errorf("no valid coin ids found")
	}
	currency := strings.ToLower(strings.TrimSpace(values["currency"]))
	if currency == "" {
		currency = "usd"
	}

	w.mu.Lock()
	w.coins, w.currency = coins, currency
	w.mu.Unlock()
	return nil
}

func (w *Widget) buildURL() string {
	w.mu.RLock()
	coins, currency := w.coins, w.currency
	w.mu.RUnlock()
	q := url.Values{}
	q.Set("vs_currency", currency)
	q.Set("ids", strings.Join(coins, ","))
	q.Set("sparkline", "true")
	q.Set("price_change_percentage", "24h")
	return "https://api.coingecko.com/api/v3/coins/markets?" + q.Encode()
}

func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	w.mu.RLock()
	n := len(w.coins)
	w.mu.RUnlock()
	if n == 0 {
		return false, "not configured"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.buildURL(), nil)
	if err != nil {
		return false, err.Error()
	}
	res, err := w.client.Do(req)
	if err != nil {
		return false, "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("unreachable: HTTP %d from CoinGecko", res.StatusCode)
	}
	return true, ""
}

func (*Widget) RedetectInterval() time.Duration { return time.Minute }
func (*Widget) Interval() time.Duration         { return 2 * time.Minute }

type coinResponse struct {
	ID                       string  `json:"id"`
	Symbol                   string  `json:"symbol"`
	CurrentPrice             float64 `json:"current_price"`
	PriceChangePercentage24h float64 `json:"price_change_percentage_24h"`
	SparklineIn7d            struct {
		Price []float64 `json:"price"`
	} `json:"sparkline_in_7d"`
}

type coinSample struct {
	ID           string    `json:"id"`
	Symbol       string    `json:"symbol"`
	Price        float64   `json:"price"`
	Change24hPct float64   `json:"change_24h_pct"`
	Sparkline    []float64 `json:"sparkline"`
}

type sample struct {
	Currency string       `json:"currency"`
	Coins    []coinSample `json:"coins"`
}

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	w.mu.RLock()
	currency := w.currency
	w.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.buildURL(), nil)
	if err != nil {
		return nil, err
	}
	res, err := w.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	var body []coinResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}

	s := sample{Currency: currency}
	for _, c := range body {
		// Downsample the ~1008-point 7d sparkline to ~48 points — plenty
		// for a small mini-graph and far less to ship/render every tick.
		s.Coins = append(s.Coins, coinSample{
			ID: c.ID, Symbol: c.Symbol, Price: c.CurrentPrice,
			Change24hPct: c.PriceChangePercentage24h,
			Sparkline:    downsample(c.SparklineIn7d.Price, 48),
		})
	}
	return json.Marshal(s)
}

func downsample(points []float64, target int) []float64 {
	if len(points) <= target || target <= 0 {
		return points
	}
	step := float64(len(points)) / float64(target)
	out := make([]float64, 0, target)
	for i := 0; i < target; i++ {
		out = append(out, points[int(float64(i)*step)])
	}
	return out
}
