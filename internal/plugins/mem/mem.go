// Package mem is the always-on memory-utilization widget.
package mem

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
	memutil "github.com/shirou/gopsutil/v3/mem"
)

func init() { plugin.Register(&Widget{}) }

type Widget struct{}

func (Widget) ID() string                { return "mem" }
func (Widget) Name() string              { return "Memory" }
func (Widget) Category() plugin.Category { return plugin.Builtin }

// Detect always succeeds: RAM stats are available on every host gopsutil
// supports, so there's no cfg-dependent gating to do — cfg is accepted only
// to satisfy the plugin.Widget interface.
func (Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	return true, ""
}

func (Widget) Interval() time.Duration { return 2 * time.Second }

type sample struct {
	Pct     float64 `json:"pct"`
	UsedGB  float64 `json:"used_gb"`
	TotalGB float64 `json:"total_gb"`
	SwapPct float64 `json:"swap_pct"`
}

const gb = 1024 * 1024 * 1024

// round2 truncates a float to 2 decimal places so the JSON payload (polled
// every Interval) doesn't carry noisy full float64 precision.
func round2(f float64) float64 {
	return math.Round(f*100) / 100
}

func (Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	vm, err := memutil.VirtualMemoryWithContext(ctx)
	if err != nil {
		return nil, err
	}
	// Swap is secondary information: hosts with swap disabled or restricted
	// /proc access can fail this call even though RAM stats above are fine,
	// so a swap read error degrades to SwapPct 0 instead of losing the whole
	// sample.
	swapPct := 0.0
	if sw, err := memutil.SwapMemoryWithContext(ctx); err == nil {
		swapPct = sw.UsedPercent
	}
	return json.Marshal(sample{
		Pct:     round2(vm.UsedPercent),
		UsedGB:  round2(float64(vm.Used) / gb),
		TotalGB: round2(float64(vm.Total) / gb),
		SwapPct: round2(swapPct),
	})
}
