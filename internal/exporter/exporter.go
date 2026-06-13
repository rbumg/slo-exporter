// Package exporter wires the SLO evaluation core to Prometheus: it runs a
// periodic refresh loop that queries Prometheus and stores results, and serves
// those results as metrics over HTTP.
package exporter

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Exporter ties together an Evaluator, a result Store, and the refresh loop.
type Exporter struct {
	eval     *Evaluator
	store    *Store
	interval time.Duration
	timeout  time.Duration
	log      *slog.Logger
	now      func() time.Time
}

// Options configures an Exporter.
type Options struct {
	// Interval is the period between refreshes.
	Interval time.Duration
	// QueryTimeout bounds the duration of a single refresh's Prometheus
	// queries. If zero, it defaults to Interval.
	QueryTimeout time.Duration
	// Logger is used for structured logging; slog.Default is used if nil.
	Logger *slog.Logger
	// Now overrides the clock, primarily for tests; time.Now is used if nil.
	Now func() time.Time
}

// New constructs an Exporter from an Evaluator, a Store, and Options.
func New(eval *Evaluator, store *Store, opts Options) *Exporter {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.QueryTimeout <= 0 {
		opts.QueryTimeout = opts.Interval
	}
	return &Exporter{
		eval:     eval,
		store:    store,
		interval: opts.Interval,
		timeout:  opts.QueryTimeout,
		log:      opts.Logger,
		now:      opts.Now,
	}
}

// RefreshOnce performs a single evaluation pass and updates the store. It is
// exported so tests can drive the loop deterministically.
func (e *Exporter) RefreshOnce(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()

	results := e.eval.EvaluateAll(ctx, e.now())
	for _, r := range results {
		e.store.Set(r)
		if r.Healthy {
			e.log.Debug("refreshed slo",
				"slo", r.Name,
				"service", r.Service,
				"budget_remaining", r.Budget.RemainingRatio,
				"alert", r.Decision.Severity.String(),
			)
		}
	}
}

// Run executes the refresh loop until ctx is cancelled. It refreshes once
// immediately, then on every interval tick.
func (e *Exporter) Run(ctx context.Context) {
	e.log.Info("starting refresh loop", "interval", e.interval.String())
	e.RefreshOnce(ctx)

	ticker := time.NewTicker(e.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			e.log.Info("refresh loop stopped")
			return
		case <-ticker.C:
			e.RefreshOnce(ctx)
		}
	}
}

// Handler builds an http.Handler serving /metrics, /healthz, and a minimal
// root page. The provided registry must already have the SLO Collector
// registered.
func Handler(reg *prometheus.Registry) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("slo-exporter\n\nSee /metrics and /healthz\n"))
	})
	return mux
}
