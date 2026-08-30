package mem

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCollect(t *testing.T) {
	w := Widget{}

	raw, err := w.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}

	var s sample
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("Collect returned invalid JSON: %v", err)
	}

	if s.Pct < 0 || s.Pct > 100 {
		t.Errorf("Pct = %v, want in [0, 100]", s.Pct)
	}
	if s.SwapPct < 0 || s.SwapPct > 100 {
		t.Errorf("SwapPct = %v, want in [0, 100]", s.SwapPct)
	}
	if s.TotalGB <= 0 {
		t.Errorf("TotalGB = %v, want > 0", s.TotalGB)
	}
	if s.UsedGB < 0 || s.UsedGB > s.TotalGB {
		t.Errorf("UsedGB = %v, want in [0, TotalGB=%v]", s.UsedGB, s.TotalGB)
	}
}

func TestRound2(t *testing.T) {
	cases := map[float64]float64{
		0:               0,
		10.006:          10.01,
		15.998237451234: 16,
		33.333333:       33.33,
	}
	for in, want := range cases {
		if got := round2(in); got != want {
			t.Errorf("round2(%v) = %v, want %v", in, got, want)
		}
	}
}
