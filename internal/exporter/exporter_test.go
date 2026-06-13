package exporter

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/rbumg/slo-exporter/internal/config"
	"github.com/rbumg/slo-exporter/internal/slo"
)

// goodQuery and totalQuery are the query templates used throughout these tests.
// The literal [window] placeholder is what the evaluator substitutes.
const (
	goodTmpl  = "sum(good[window])"
	totalTmpl = "sum(total[window])"
)

// programFake registers values for every window the default alert policy plus
// the SLO window need, expressing the good/total counts as a failure ratio.
// failureRatio is the fraction of events that fail in the burn windows;
// windowRatio is the fraction that fail over the full SLO window.
func programFake(f *fakeAPI, sloWindow time.Duration, total, windowFailRatio, burnFailRatio float64) {
	windows := slo.WindowDurations(slo.DefaultBurnRateAlerts())
	register := func(d time.Duration, failRatio float64) {
		dur := promDuration(d)
		bad := total * failRatio
		f.set(strings.ReplaceAll(goodTmpl, "[window]", "["+dur+"]"), total-bad)
		f.set(strings.ReplaceAll(totalTmpl, "[window]", "["+dur+"]"), total)
	}
	register(sloWindow, windowFailRatio)
	for _, w := range windows {
		register(w.Duration, burnFailRatio)
	}
}

func newTestSLO() config.SLO {
	return config.SLO{
		Name:       "checkout-availability",
		Service:    "checkout",
		Objective:  0.99,
		Window:     config.Duration(30 * 24 * time.Hour),
		GoodQuery:  goodTmpl,
		TotalQuery: totalTmpl,
	}
}

func buildExporter(t *testing.T, f *fakeAPI) (*Exporter, *Store) {
	t.Helper()
	store := NewStore()
	eval := NewEvaluator(f, []config.SLO{newTestSLO()}, nil, discardLogger())
	exp := New(eval, store, Options{
		Interval: time.Hour, // irrelevant; we drive RefreshOnce directly
		Now:      func() time.Time { return time.Unix(1_700_000_000, 0) },
		Logger:   discardLogger(),
	})
	return exp, store
}

func TestRefreshHealthy(t *testing.T) {
	f := newFakeAPI()
	// 0.5% failures over the SLO window: half of the 1% budget consumed.
	// Burn windows quiet (0.1% failures -> 0.1x burn).
	programFake(f, 30*24*time.Hour, 100000, 0.005, 0.001)

	exp, store := buildExporter(t, f)
	exp.RefreshOnce(context.Background())

	got := store.Snapshot()
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
	r := got[0]
	if !r.Healthy {
		t.Fatal("expected healthy result")
	}
	if r.Decision.Firing {
		t.Errorf("expected no alert, got %v", r.Decision.Severity)
	}
	// 0.5% failure of a 1% budget => 50% remaining.
	if d := r.Budget.RemainingRatio - 0.5; d < -1e-6 || d > 1e-6 {
		t.Errorf("RemainingRatio = %g, want 0.5", r.Budget.RemainingRatio)
	}
}

func TestRefreshFastBurnPages(t *testing.T) {
	f := newFakeAPI()
	// 15% failures across every burn window: 15x burn against a 1% budget,
	// well over the 14.4x fast-burn page threshold for the 1h/5m tier.
	programFake(f, 30*24*time.Hour, 10000, 0.02, 0.15)

	exp, store := buildExporter(t, f)
	exp.RefreshOnce(context.Background())

	r := store.Snapshot()[0]
	if !r.Decision.Firing || r.Decision.Severity != slo.Page {
		t.Fatalf("expected Page alert, got firing=%v severity=%v", r.Decision.Firing, r.Decision.Severity)
	}
}

func TestRefreshSlowBurnTickets(t *testing.T) {
	f := newFakeAPI()
	// 3.5% failures: 3.5x burn. Above the 3x ticket tier (24h/2h) but below
	// the 6x page tier, so this should ticket rather than page.
	programFake(f, 30*24*time.Hour, 10000, 0.02, 0.035)

	exp, store := buildExporter(t, f)
	exp.RefreshOnce(context.Background())

	r := store.Snapshot()[0]
	if !r.Decision.Firing || r.Decision.Severity != slo.Ticket {
		t.Fatalf("expected Ticket alert, got firing=%v severity=%v", r.Decision.Firing, r.Decision.Severity)
	}
}

func TestRefreshExhaustedBudget(t *testing.T) {
	f := newFakeAPI()
	// 3% failures over the SLO window against a 1% budget: 300% consumed,
	// so the budget is fully exhausted and remaining is clamped at 0.
	programFake(f, 30*24*time.Hour, 10000, 0.03, 0.001)

	exp, store := buildExporter(t, f)
	exp.RefreshOnce(context.Background())

	r := store.Snapshot()[0]
	if !r.Budget.Exhausted() {
		t.Fatalf("expected exhausted budget, remaining=%g", r.Budget.RemainingRatio)
	}
	if r.Budget.RemainingRatio != 0 {
		t.Errorf("RemainingRatio = %g, want 0", r.Budget.RemainingRatio)
	}
}

func TestRefreshQueryFailureMarksUnhealthy(t *testing.T) {
	f := newFakeAPI()
	programFake(f, 30*24*time.Hour, 10000, 0.005, 0.001)
	f.failNext = true

	exp, store := buildExporter(t, f)
	exp.RefreshOnce(context.Background())

	r := store.Snapshot()[0]
	if r.Healthy {
		t.Fatal("expected unhealthy result after query failure")
	}
}

func TestRunLoopStopsOnContextCancel(t *testing.T) {
	f := newFakeAPI()
	programFake(f, 30*24*time.Hour, 10000, 0.005, 0.001)
	store := NewStore()
	eval := NewEvaluator(f, []config.SLO{newTestSLO()}, nil, discardLogger())
	exp := New(eval, store, Options{
		Interval: 10 * time.Millisecond,
		Logger:   discardLogger(),
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		exp.Run(ctx)
		close(done)
	}()

	// Give the loop time to perform at least the immediate refresh plus a tick.
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return after context cancel")
	}
	if f.callCount() == 0 {
		t.Fatal("expected the loop to issue queries")
	}
}

// TestCollectorMetrics verifies the collector emits the expected metric
// families through a real registry gather.
func TestCollectorMetrics(t *testing.T) {
	f := newFakeAPI()
	programFake(f, 30*24*time.Hour, 100000, 0.005, 0.001)
	exp, store := buildExporter(t, f)
	exp.RefreshOnce(context.Background())

	reg := prometheus.NewRegistry()
	reg.MustRegister(NewCollector(store))

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}

	want := map[string]bool{
		"slo_objective":                    false,
		"slo_error_budget_remaining_ratio": false,
		"slo_burn_rate":                    false,
		"slo_alert_firing":                 false,
		"slo_up":                           false,
	}
	for _, mf := range mfs {
		if _, ok := want[mf.GetName()]; ok {
			want[mf.GetName()] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("metric %q not exported", name)
		}
	}

	// slo_up must be exactly 1 for the healthy SLO.
	for _, mf := range mfs {
		if mf.GetName() == "slo_up" {
			assertSingleValue(t, mf.GetMetric(), 1)
		}
	}
}

func assertSingleValue(t *testing.T, metrics []*dto.Metric, want float64) {
	t.Helper()
	if len(metrics) != 1 {
		t.Fatalf("expected 1 metric, got %d", len(metrics))
	}
	got := metrics[0].GetGauge().GetValue()
	if got != want {
		t.Errorf("metric value = %g, want %g", got, want)
	}
}
