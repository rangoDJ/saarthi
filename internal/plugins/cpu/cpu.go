// Package cpu is the always-on CPU-utilization widget.
package cpu

import (
	"context"
	"encoding/json"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugin"
	cpuutil "github.com/shirou/gopsutil/v3/cpu"
)

func init() { plugin.Register(&Widget{}) }

type Widget struct{}

func (Widget) ID() string                { return "cpu" }
func (Widget) Name() string              { return "CPU" }
func (Widget) Category() plugin.Category { return plugin.Builtin }

func (Widget) Detect(ctx context.Context, cfg plugin.Config) (bool, string) {
	return true, ""
}

func (Widget) Interval() time.Duration { return 2 * time.Second }

type sample struct {
	Pct float64 `json:"pct"`
}

func (Widget) Collect(ctx context.Context) (json.RawMessage, error) {
	// Percent(interval, false) with a non-zero interval blocks for that long
	// and returns a single overall-utilization sample computed internally by
	// gopsutil — simpler and less error-prone than hand-rolling our own
	// delta-of-/proc/stat tracking across ticks.
	pcts, err := cpuutil.PercentWithContext(ctx, 500*time.Millisecond, false)
	if err != nil {
		return nil, err
	}
	pct := 0.0
	if len(pcts) > 0 {
		pct = pcts[0]
	}
	return json.Marshal(sample{Pct: pct})
}
