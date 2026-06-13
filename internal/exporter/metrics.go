package exporter

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/rbumg/slo-exporter/internal/slo"
)

// Result is the most recently computed state for a single SLO. It is produced
// by the refresh loop and consumed by the collector.
type Result struct {
	Name      string
	Service   string
	Objective float64

	// Budget is the error-budget state over the full SLO window.
	Budget slo.Budget

	// BurnRates maps each window duration string to its measured burn rate.
	BurnRates slo.WindowBurnRates

	// Decision is the outcome of the multi-window alert evaluation.
	Decision slo.AlertDecision

	// Healthy is false when the SLO could not be evaluated (e.g. a query
	// failed). Unhealthy SLOs are still surfaced via the slo_up metric.
	Healthy bool
}

// Store holds the latest Result per SLO name and is safe for concurrent use by
// the refresh loop (writer) and the collector (reader).
type Store struct {
	mu      sync.RWMutex
	results map[string]Result
}

// NewStore returns an empty Store.
func NewStore() *Store {
	return &Store{results: make(map[string]Result)}
}

// Set replaces the stored result for an SLO.
func (s *Store) Set(r Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[r.Name] = r
}

// Snapshot returns a copy of all current results, ordered is not guaranteed.
func (s *Store) Snapshot() []Result {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Result, 0, len(s.results))
	for _, r := range s.results {
		out = append(out, r)
	}
	return out
}

// Collector exposes the contents of a Store as Prometheus metrics. It is a
// custom collector so that metric values always reflect the latest refresh
// without per-metric bookkeeping.
type Collector struct {
	store *Store

	objective       *prometheus.Desc
	budgetRemaining *prometheus.Desc
	budgetBadEvents *prometheus.Desc
	burnRate        *prometheus.Desc
	alertFiring     *prometheus.Desc
	up              *prometheus.Desc
}

// NewCollector builds a Collector reading from store.
func NewCollector(store *Store) *Collector {
	sloLabels := []string{"slo", "service"}
	return &Collector{
		store: store,
		objective: prometheus.NewDesc(
			"slo_objective",
			"The configured SLO objective as a success ratio in (0, 1).",
			sloLabels, nil,
		),
		budgetRemaining: prometheus.NewDesc(
			"slo_error_budget_remaining_ratio",
			"Fraction of the error budget remaining over the SLO window, in [0, 1].",
			sloLabels, nil,
		),
		budgetBadEvents: prometheus.NewDesc(
			"slo_error_budget_remaining_events",
			"Absolute number of additional bad events the budget can still absorb.",
			sloLabels, nil,
		),
		burnRate: prometheus.NewDesc(
			"slo_burn_rate",
			"Error-budget burn rate per window, as a multiple of the sustainable rate.",
			append(append([]string{}, sloLabels...), "window"), nil,
		),
		alertFiring: prometheus.NewDesc(
			"slo_alert_firing",
			"1 when a multi-window burn-rate alert of the given severity is firing for the SLO, else 0.",
			append(append([]string{}, sloLabels...), "severity"), nil,
		),
		up: prometheus.NewDesc(
			"slo_up",
			"1 when the SLO was evaluated successfully on the last refresh, else 0.",
			sloLabels, nil,
		),
	}
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.objective
	ch <- c.budgetRemaining
	ch <- c.budgetBadEvents
	ch <- c.burnRate
	ch <- c.alertFiring
	ch <- c.up
}

// severities is the fixed set of severities reported by slo_alert_firing, so
// that resolved alerts emit an explicit 0 rather than a gap in the series.
var severities = []slo.Severity{slo.Page, slo.Ticket}

// Collect implements prometheus.Collector.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	for _, r := range c.store.Snapshot() {
		lbl := []string{r.Name, r.Service}

		up := 0.0
		if r.Healthy {
			up = 1.0
		}
		ch <- prometheus.MustNewConstMetric(c.up, prometheus.GaugeValue, up, lbl...)

		// Only emit value metrics for SLOs that evaluated cleanly; stale or
		// failed evaluations should not masquerade as fresh data.
		if !r.Healthy {
			continue
		}

		ch <- prometheus.MustNewConstMetric(c.objective, prometheus.GaugeValue, r.Objective, lbl...)
		ch <- prometheus.MustNewConstMetric(c.budgetRemaining, prometheus.GaugeValue, r.Budget.RemainingRatio, lbl...)
		ch <- prometheus.MustNewConstMetric(c.budgetBadEvents, prometheus.GaugeValue, r.Budget.RemainingBadEvents, lbl...)

		for window, rate := range r.BurnRates {
			ch <- prometheus.MustNewConstMetric(
				c.burnRate, prometheus.GaugeValue, rate,
				append(append([]string{}, lbl...), window)...,
			)
		}

		for _, sev := range severities {
			firing := 0.0
			if r.Decision.Firing && r.Decision.Severity == sev {
				firing = 1.0
			}
			ch <- prometheus.MustNewConstMetric(
				c.alertFiring, prometheus.GaugeValue, firing,
				append(append([]string{}, lbl...), sev.String())...,
			)
		}
	}
}
