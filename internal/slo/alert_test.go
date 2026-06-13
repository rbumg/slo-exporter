package slo

import "testing"

// rates is a helper to build a WindowBurnRates from window/value pairs keyed by
// the canonical duration string.
func rates(pairs map[string]float64) WindowBurnRates {
	out := make(WindowBurnRates, len(pairs))
	for k, v := range pairs {
		out[dur(k).String()] = v
	}
	return out
}

func TestEvaluate(t *testing.T) {
	alerts := DefaultBurnRateAlerts()

	tests := []struct {
		name       string
		rates      WindowBurnRates
		wantFiring bool
		wantSev    Severity
	}{
		{
			name: "healthy: all windows below threshold",
			rates: rates(map[string]float64{
				"1h": 0.2, "5m": 0.1,
				"6h": 0.1, "30m": 0.1,
				"24h": 0.2, "2h": 0.1,
				"72h": 0.2,
			}),
			wantFiring: false,
			wantSev:    None,
		},
		{
			name: "fast burn pages: 1h and 5m both over 14.4x",
			rates: rates(map[string]float64{
				"1h": 15, "5m": 20,
				"6h": 7, "30m": 8,
				"24h": 0, "2h": 0,
				"72h": 0,
			}),
			wantFiring: true,
			wantSev:    Page,
		},
		{
			name: "second page tier: 6h and 30m over 6x but 1h/5m not over 14.4x",
			rates: rates(map[string]float64{
				"1h": 7, "5m": 7,
				"6h": 6.5, "30m": 6.5,
				"24h": 0, "2h": 0,
				"72h": 0,
			}),
			wantFiring: true,
			wantSev:    Page,
		},
		{
			name: "slow burn ticket: 24h and 2h over 3x",
			rates: rates(map[string]float64{
				"1h": 2, "5m": 2,
				"6h": 2, "30m": 2,
				"24h": 3.5, "2h": 4,
				"72h": 1.5,
			}),
			wantFiring: true,
			wantSev:    Ticket,
		},
		{
			name: "slowest ticket tier: 72h and 6h over 1x",
			rates: rates(map[string]float64{
				"1h": 0.5, "5m": 0.5,
				"30m": 0.5,
				"24h": 0.5, "2h": 0.5,
				"72h": 1.2, "6h": 1.1,
			}),
			wantFiring: true,
			wantSev:    Ticket,
		},
		{
			name: "long window high but short window low does not fire",
			rates: rates(map[string]float64{
				"1h": 20, "5m": 0.1, // short window has recovered
				"6h": 0, "30m": 0,
				"24h": 0, "2h": 0,
				"72h": 0,
			}),
			wantFiring: false,
			wantSev:    None,
		},
		{
			name: "short window high but long window low does not fire",
			rates: rates(map[string]float64{
				"1h": 0.1, "5m": 50, // brief spike, not yet sustained
				"6h": 0, "30m": 0,
				"24h": 0, "2h": 0,
				"72h": 0,
			}),
			wantFiring: false,
			wantSev:    None,
		},
		{
			name:       "missing windows do not fire",
			rates:      WindowBurnRates{},
			wantFiring: false,
			wantSev:    None,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Evaluate(alerts, tt.rates)
			if d.Firing != tt.wantFiring {
				t.Errorf("Firing = %v, want %v", d.Firing, tt.wantFiring)
			}
			if d.Severity != tt.wantSev {
				t.Errorf("Severity = %v, want %v", d.Severity, tt.wantSev)
			}
		})
	}
}

func TestEvaluatePagePrecedesTicket(t *testing.T) {
	// When both a page tier and a ticket tier would fire, the page tier (listed
	// first) must win.
	alerts := DefaultBurnRateAlerts()
	r := rates(map[string]float64{
		"1h": 100, "5m": 100, // page tier 1
		"6h": 100, "30m": 100, // page tier 2 (6h also used by ticket tier 2)
		"24h": 100, "2h": 100, // ticket tier 1
		"72h": 100, // ticket tier 2
	})
	d := Evaluate(alerts, r)
	if !d.Firing || d.Severity != Page {
		t.Fatalf("expected Page firing, got firing=%v severity=%v", d.Firing, d.Severity)
	}
}

func TestSeverityString(t *testing.T) {
	cases := map[Severity]string{None: "none", Ticket: "ticket", Page: "page"}
	for sev, want := range cases {
		if got := sev.String(); got != want {
			t.Errorf("Severity(%d).String() = %q, want %q", sev, got, want)
		}
	}
}

func TestWindowDurations(t *testing.T) {
	ws := WindowDurations(DefaultBurnRateAlerts())
	// Distinct durations: 1h, 5m, 6h, 30m, 24h, 2h, 72h = 7 (6h appears once).
	if len(ws) != 7 {
		t.Fatalf("expected 7 distinct windows, got %d: %v", len(ws), ws)
	}
	seen := make(map[string]bool)
	for _, w := range ws {
		if seen[w.Duration.String()] {
			t.Errorf("duplicate window %s", w.Duration)
		}
		seen[w.Duration.String()] = true
	}
}
