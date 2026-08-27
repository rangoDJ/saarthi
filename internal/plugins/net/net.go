// Package net is the always-on network-throughput widget. It is the sole
// owner of the rate computation (bytes/sec from successive cumulative
// counters) — the scheduler guarantees only one goroutine ever calls
// Collect for this widget, so there's no risk of two readers computing
// deltas against the same previous-sample state and corrupting each other,
// which is exactly the race the original Python implementation had to fix
// by centralizing collection into a single background loop.
package net

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
	netutil "github.com/shirou/gopsutil/v3/net"
)

func init() { plugin.Register(&Widget{}) }

type Widget struct {
	prevTime    time.Time
	prevRxBytes uint64
	prevTxBytes uint64
	havePrev    bool
}

func (*Widget) ID() string                { return "net" }
func (*Widget) Name() string              { return "Network" }
func (*Widget) Category() plugin.Category { return plugin.Builtin }

func (*Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	return true, ""
}

func (*Widget) Interval() time.Duration { return 2 * time.Second }

type sample struct {
	RxBps float64 `json:"rx_bps"`
	TxBps float64 `json:"tx_bps"`
}

func isLoopback(name string) bool {
	n := strings.ToLower(name)
	return n == "lo" || strings.HasPrefix(n, "loopback")
}

func (w *Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	counters, err := netutil.IOCountersWithContext(ctx, true)
	if err != nil {
		return nil, err
	}

	var rx, tx uint64
	for _, c := range counters {
		if isLoopback(c.Name) {
			continue
		}
		rx += c.BytesRecv
		tx += c.BytesSent
	}

	now := time.Now()
	var s sample
	if w.havePrev {
		elapsed := now.Sub(w.prevTime).Seconds()
		if elapsed > 0 && rx >= w.prevRxBytes && tx >= w.prevTxBytes {
			s.RxBps = float64(rx-w.prevRxBytes) / elapsed
			s.TxBps = float64(tx-w.prevTxBytes) / elapsed
		}
	}
	w.prevRxBytes, w.prevTxBytes, w.prevTime, w.havePrev = rx, tx, now, true

	return json.Marshal(s)
}
