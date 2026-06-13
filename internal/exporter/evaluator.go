package exporter

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/rbumg/slo-exporter/internal/config"
	"github.com/rbumg/slo-exporter/internal/promclient"
	"github.com/rbumg/slo-exporter/internal/slo"
)

// windowPlaceholder is replaced in the configured good/total queries with the
// concrete burn window before each query, e.g. "[5m]" or "[1h]".
const windowPlaceholder = "[window]"

// Evaluator computes SLO results by querying Prometheus. It is independent of
// the HTTP serving and metric registration concerns.
type Evaluator struct {
	api    promclient.PromAPI
	slos   []config.SLO
	alerts []slo.BurnRateAlert
	log    *slog.Logger

	// windows is the distinct set of burn windows referenced by the alert
	// policy, computed once.
	windows []slo.Window
}

// NewEvaluator builds an Evaluator for the given SLOs using the supplied alert
// policy. If alerts is nil, slo.DefaultBurnRateAlerts is used.
func NewEvaluator(api promclient.PromAPI, slos []config.SLO, alerts []slo.BurnRateAlert, log *slog.Logger) *Evaluator {
	if alerts == nil {
		alerts = slo.DefaultBurnRateAlerts()
	}
	if log == nil {
		log = slog.Default()
	}
	return &Evaluator{
		api:     api,
		slos:    slos,
		alerts:  alerts,
		log:     log,
		windows: slo.WindowDurations(alerts),
	}
}

// EvaluateAll evaluates every configured SLO and returns one Result each. The
// returned slice always has one entry per SLO, with Healthy=false for any SLO
// whose queries failed.
func (e *Evaluator) EvaluateAll(ctx context.Context, now time.Time) []Result {
	out := make([]Result, 0, len(e.slos))
	for _, s := range e.slos {
		out = append(out, e.evaluate(ctx, s, now))
	}
	return out
}

// evaluate computes the budget and burn rates for a single SLO.
func (e *Evaluator) evaluate(ctx context.Context, s config.SLO, now time.Time) Result {
	res := Result{
		Name:      s.Name,
		Service:   s.Service,
		Objective: s.Objective,
		BurnRates: make(slo.WindowBurnRates, len(e.windows)),
	}

	// Error budget over the full SLO window.
	good, total, err := e.goodTotal(ctx, s, time.Duration(s.Window), now)
	if err != nil {
		e.log.Error("evaluate slo window failed", "slo", s.Name, "service", s.Service, "err", err)
		return res
	}
	res.Budget = slo.ComputeBudget(s.Objective, good, total)

	// Burn rate over each distinct alert window.
	for _, w := range e.windows {
		g, t, err := e.goodTotal(ctx, s, w.Duration, now)
		if err != nil {
			e.log.Error("evaluate burn window failed", "slo", s.Name, "window", w.Duration.String(), "err", err)
			return res
		}
		res.BurnRates[w.Duration.String()] = slo.BurnRate(s.Objective, g, t)
	}

	res.Decision = slo.Evaluate(e.alerts, res.BurnRates)
	res.Healthy = true
	return res
}

// goodTotal runs the good and total queries for a window and returns their
// scalar results.
func (e *Evaluator) goodTotal(ctx context.Context, s config.SLO, window time.Duration, now time.Time) (good, total float64, err error) {
	good, err = e.scalar(ctx, s.GoodQuery, window, now)
	if err != nil {
		return 0, 0, fmt.Errorf("good query: %w", err)
	}
	total, err = e.scalar(ctx, s.TotalQuery, window, now)
	if err != nil {
		return 0, 0, fmt.Errorf("total query: %w", err)
	}
	return good, total, nil
}

// scalar substitutes the window into a query template, runs it, and reduces the
// result to a single float.
func (e *Evaluator) scalar(ctx context.Context, query string, window time.Duration, now time.Time) (float64, error) {
	q := strings.ReplaceAll(query, windowPlaceholder, "["+promDuration(window)+"]")
	val, warnings, err := e.api.Query(ctx, q, now)
	if err != nil {
		return 0, fmt.Errorf("query %q: %w", q, err)
	}
	for _, w := range warnings {
		e.log.Warn("prometheus query warning", "query", q, "warning", w)
	}
	f, err := promclient.ScalarResult(val)
	if err != nil {
		return 0, fmt.Errorf("query %q: %w", q, err)
	}
	return f, nil
}

// promDuration renders a duration in Prometheus range-vector syntax. Prometheus
// does not accept the compound form that time.Duration.String produces (e.g.
// "1h0m0s"), so this emits the most natural single- or two-unit form.
func promDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	if d%time.Second == 0 {
		return fmt.Sprintf("%ds", d/time.Second)
	}
	return d.String()
}
