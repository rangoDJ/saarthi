// Package stocks is a stock watchlist backed by Finnhub
// (https://finnhub.io), chosen for its free tier's generous rate limit
// (60 requests/minute) — a small watchlist polled every couple of minutes
// stays well under that with room to spare. Requires a free API key from
// finnhub.io (no credit card).
//
// (An earlier version of this plugin scraped Google Finance instead. That
// was reverted: Google Finance's current page has no stable HTML markup
// for price data anymore — it's buried in obfuscated internal JSON that
// shifts across deployments — on top of scraping violating Google's ToS.
// Finnhub's documented API has neither problem.)
//
// Historical candle data (for the mini sparkline) is a separate, often
// more restricted endpoint on free-tier accounts, so it's fetched
// best-effort: if it's unavailable for the account/symbol, the widget
// still reports the live quote and simply omits the sparkline rather than
// failing outright.
package stocks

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

const TypeID = "stocks"

func init() {
	plugin.RegisterFactory(TypeID, "Stock Watchlist", func() plugin.Widget {
		return &Widget{client: &http.Client{Timeout: 8 * time.Second}}
	})
}

type Widget struct {
	id      string
	mu      sync.RWMutex
	apiKey  string
	symbols []string
	// Always non-nil — see traefik.Widget's client field comment for why
	// this can't be lazily initialized inside ApplySettings.
	client *http.Client
}

func (w *Widget) SetID(id string)         { w.id = id }
func (w *Widget) ID() string              { return w.id }
func (*Widget) Name() string              { return "Stock Watchlist" }
func (*Widget) Category() plugin.Category { return plugin.Optional }

func (*Widget) SettingsFields() []plugin.SettingField {
	return []plugin.SettingField{
		{Key: "api_key", Label: "Finnhub API key", Type: plugin.FieldSecret, Required: true},
		{Key: "symbols", Label: "Symbols (comma-separated)", Type: plugin.FieldText, Required: true, Placeholder: "AAPL,MSFT,TSLA"},
	}
}

func (w *Widget) ApplySettings(values map[string]string) error {
	var symbols []string
	for _, s := range strings.Split(values["symbols"], ",") {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" {
			symbols = append(symbols, s)
		}
	}
	if strings.TrimSpace(values["symbols"]) != "" && len(symbols) == 0 {
		return fmt.Errorf("no valid symbols found")
	}
	w.mu.Lock()
	w.apiKey, w.symbols = values["api_key"], symbols
	w.mu.Unlock()
	return nil
}

func (w *Widget) get(ctx context.Context, path string, q url.Values) (*http.Response, error) {
	w.mu.RLock()
	key, client := w.apiKey, w.client
	w.mu.RUnlock()
	q.Set("token", key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://finnhub.io/api/v1"+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

func (w *Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	w.mu.RLock()
	symbols := w.symbols
	w.mu.RUnlock()
	if len(symbols) == 0 {
		return false, "not configured"
	}
	res, err := w.get(ctx, "/quote", url.Values{"symbol": {symbols[0]}})
	if err != nil {
		return false, "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return false, "unauthorized: check the API key"
	}
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("unreachable: HTTP %d from Finnhub", res.StatusCode)
	}
	return true, ""
}

func (*Widget) RedetectInterval() time.Duration { return time.Minute }
func (*Widget) Interval() time.Duration         { return 2 * time.Minute }

type quoteResponse struct {
	C  float64 `json:"c"`  // current price
	D  float64 `json:"d"`  // change
	DP float64 `json:"dp"` // percent change
	PC float64 `json:"pc"` // previous close
}

type candleResponse struct {
	C []float64 `json:"c"` // close prices
	S string    `json:"s"` // status: "ok" or "no_data"
}

type stockSample struct {
	Symbol    string    `json:"symbol"`
	Price     float64   `json:"price"`
	ChangePct float64   `json:"change_pct"`
	Sparkline []float64 `json:"sparkline,omitempty"`
}

type sample struct {
	Stocks []stockSample `json:"stocks"`
}

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	w.mu.RLock()
	symbols := append([]string(nil), w.symbols...)
	w.mu.RUnlock()

	s := sample{}
	now := time.Now()
	from := strconv.FormatInt(now.AddDate(0, 0, -30).Unix(), 10)
	to := strconv.FormatInt(now.Unix(), 10)

	for _, sym := range symbols {
		var st stockSample
		st.Symbol = sym

		if res, err := w.get(ctx, "/quote", url.Values{"symbol": {sym}}); err == nil {
			var q quoteResponse
			if json.NewDecoder(res.Body).Decode(&q) == nil {
				st.Price, st.ChangePct = q.C, q.DP
			}
			res.Body.Close()
		}

		if res, err := w.get(ctx, "/stock/candle", url.Values{
			"symbol": {sym}, "resolution": {"D"}, "from": {from}, "to": {to},
		}); err == nil {
			var c candleResponse
			if json.NewDecoder(res.Body).Decode(&c) == nil && c.S == "ok" {
				st.Sparkline = c.C
			}
			res.Body.Close()
		}

		s.Stocks = append(s.Stocks, st)
	}
	return json.Marshal(s)
}
