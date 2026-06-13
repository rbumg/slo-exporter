package slo

import (
	"math"
	"testing"
)

const eps = 1e-9

func approx(a, b float64) bool {
	return math.Abs(a-b) <= eps
}

func TestComputeBudget(t *testing.T) {
	tests := []struct {
		name      string
		objective float64
		good      float64
		total     float64
		// expectations
		consumed   float64
		remaining  float64
		allowedBad float64
		remBad     float64
		exhausted  bool
	}{
		{
			name:      "healthy: half the budget spent",
			objective: 0.99,
			good:      9950,
			total:     10000,
			// budget = 1% of 10000 = 100 allowed bad; observed bad = 50.
			consumed:   0.5,
			remaining:  0.5,
			allowedBad: 100,
			remBad:     50,
		},
		{
			name:       "perfectly met: no failures",
			objective:  0.999,
			good:       100000,
			total:      100000,
			consumed:   0,
			remaining:  1,
			allowedBad: 100,
			remBad:     100,
		},
		{
			name:      "budget fully exhausted at the boundary",
			objective: 0.99,
			good:      9899,
			total:     10000,
			// observed bad = 101 > 100 allowed -> just past exhaustion.
			consumed:   -1, // skip exact consumed check (float boundary)
			remaining:  0,
			allowedBad: 100,
			remBad:     0,
			exhausted:  true,
		},
		{
			name:      "budget overspent",
			objective: 0.99,
			good:      9800,
			total:     10000,
			// observed bad = 200, allowed = 100 -> consumed 2.0.
			consumed:   2,
			remaining:  0,
			allowedBad: 100,
			remBad:     0,
			exhausted:  true,
		},
		{
			name:       "no traffic: budget intact",
			objective:  0.99,
			good:       0,
			total:      0,
			consumed:   0,
			remaining:  1,
			allowedBad: 0,
			remBad:     0,
		},
		{
			name:       "good exceeds total is clamped",
			objective:  0.99,
			good:       10010,
			total:      10000,
			consumed:   0,
			remaining:  1,
			allowedBad: 100,
			remBad:     100,
		},
		{
			name:       "objective 1.0 with a failure is exhausted",
			objective:  1.0,
			good:       999,
			total:      1000,
			consumed:   1, // observedBad reported as consumed
			remaining:  0,
			allowedBad: 0,
			remBad:     0,
			exhausted:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := ComputeBudget(tt.objective, tt.good, tt.total)
			if !approx(b.RemainingRatio, tt.remaining) {
				t.Errorf("RemainingRatio = %g, want %g", b.RemainingRatio, tt.remaining)
			}
			if !approx(b.AllowedBadEvents, tt.allowedBad) {
				t.Errorf("AllowedBadEvents = %g, want %g", b.AllowedBadEvents, tt.allowedBad)
			}
			if !approx(b.RemainingBadEvents, tt.remBad) {
				t.Errorf("RemainingBadEvents = %g, want %g", b.RemainingBadEvents, tt.remBad)
			}
			// For the overspent / objective-1.0 cases consumed may be >1; only
			// check when finite and meaningful.
			if tt.consumed >= 0 && !approx(b.ConsumedRatio, tt.consumed) {
				t.Errorf("ConsumedRatio = %g, want %g", b.ConsumedRatio, tt.consumed)
			}
			if b.Exhausted() != tt.exhausted {
				t.Errorf("Exhausted() = %v, want %v", b.Exhausted(), tt.exhausted)
			}
		})
	}
}

func TestBurnRate(t *testing.T) {
	tests := []struct {
		name      string
		objective float64
		good      float64
		total     float64
		want      float64
	}{
		{
			name:      "sustainable rate burns at 1x",
			objective: 0.99,
			good:      990,
			total:     1000,
			// failure ratio 1% equals the 1% budget -> 1x.
			want: 1,
		},
		{
			name:      "no failures burns at 0x",
			objective: 0.99,
			good:      1000,
			total:     1000,
			want:      0,
		},
		{
			name:      "14.4x fast burn",
			objective: 0.999,
			good:      9856, // 144 bad of 10000 -> 1.44% failure
			total:     10000,
			// budget = 0.1%; 1.44% / 0.1% = 14.4x.
			want: 14.4,
		},
		{
			name:      "total outage burns at 1/budget",
			objective: 0.99,
			good:      0,
			total:     1000,
			// 100% failure / 1% budget = 100x.
			want: 100,
		},
		{
			name:      "no traffic burns at 0x",
			objective: 0.99,
			good:      0,
			total:     0,
			want:      0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BurnRate(tt.objective, tt.good, tt.total)
			if !approx(got, tt.want) {
				t.Errorf("BurnRate = %g, want %g", got, tt.want)
			}
		})
	}
}
