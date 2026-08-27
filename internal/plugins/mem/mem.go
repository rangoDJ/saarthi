// Package mem is the always-on memory-utilization widget.
package mem

import (
	"context"
	"encoding/json"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
	memutil "github.com/shirou/gopsutil/v3/mem"
)

func init() { plugin.Register(&Widget{}) }

type Widget struct{}

func (Widget) ID() string                { return "mem" }
func (Widget) Name() string              { return "Memory" }
func (Widget) Category() plugin.Category { return plugin.Builtin }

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

func (Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	vm, err := memutil.VirtualMemoryWithContext(ctx)
	if err != nil {
		return nil, err
	}
	sw, err := memutil.SwapMemoryWithContext(ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(sample{
		Pct:     vm.UsedPercent,
		UsedGB:  float64(vm.Used) / gb,
		TotalGB: float64(vm.Total) / gb,
		SwapPct: sw.UsedPercent,
	})
}
