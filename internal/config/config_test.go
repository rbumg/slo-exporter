package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTemp(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "slos.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	return p
}

func TestLoadValid(t *testing.T) {
	p := writeTemp(t, `
slos:
  - name: checkout-availability
    service: checkout
    objective: 0.999
    window: 30d
    good_query: sum(rate(http_requests_total{job="checkout",code!~"5.."}[window]))
    total_query: sum(rate(http_requests_total{job="checkout"}[window]))
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.SLOs) != 1 {
		t.Fatalf("expected 1 slo, got %d", len(cfg.SLOs))
	}
	s := cfg.SLOs[0]
	if s.Name != "checkout-availability" || s.Service != "checkout" {
		t.Errorf("unexpected identity: %+v", s)
	}
	if s.Objective != 0.999 {
		t.Errorf("objective = %g", s.Objective)
	}
	if time.Duration(s.Window) != 30*24*time.Hour {
		t.Errorf("window = %s, want 720h", time.Duration(s.Window))
	}
}

func TestValidateErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"empty", `slos: []`},
		{"missing name", `
slos:
  - service: s
    objective: 0.99
    window: 1d
    good_query: g
    total_query: t
`},
		{"missing service", `
slos:
  - name: n
    objective: 0.99
    window: 1d
    good_query: g
    total_query: t
`},
		{"objective zero", `
slos:
  - name: n
    service: s
    objective: 0
    window: 1d
    good_query: g
    total_query: t
`},
		{"objective one", `
slos:
  - name: n
    service: s
    objective: 1
    window: 1d
    good_query: g
    total_query: t
`},
		{"objective over one", `
slos:
  - name: n
    service: s
    objective: 1.5
    window: 1d
    good_query: g
    total_query: t
`},
		{"empty good query", `
slos:
  - name: n
    service: s
    objective: 0.99
    window: 1d
    good_query: ""
    total_query: t
`},
		{"empty total query", `
slos:
  - name: n
    service: s
    objective: 0.99
    window: 1d
    good_query: g
    total_query: ""
`},
		{"duplicate name", `
slos:
  - name: dup
    service: s
    objective: 0.99
    window: 1d
    good_query: g
    total_query: t
  - name: dup
    service: s2
    objective: 0.99
    window: 1d
    good_query: g
    total_query: t
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := writeTemp(t, tt.body)
			if _, err := Load(p); err == nil {
				t.Fatalf("expected error for %s, got nil", tt.name)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load("/no/such/file.yaml"); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
		err  bool
	}{
		{"30d", 30 * 24 * time.Hour, false},
		{"1d", 24 * time.Hour, false},
		{"1d12h", 36 * time.Hour, false},
		{"90m", 90 * time.Minute, false},
		{"1h30m", 90 * time.Minute, false},
		{"5m", 5 * time.Minute, false},
		{"", 0, true},
		{"0d", 0, true},
		{"abc", 0, true},
		{"1x", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseDuration(tt.in)
			if tt.err {
				if err == nil {
					t.Fatalf("expected error for %q", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("ParseDuration(%q) = %s, want %s", tt.in, got, tt.want)
			}
		})
	}
}
