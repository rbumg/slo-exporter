// Package slo contains the pure, deterministic core of the exporter: error
// budget accounting and the Google SRE multi-window, multi-burn-rate alerting
// logic. Nothing in this package performs I/O, so all of it is trivially unit
// testable.
package slo

import (
	"fmt"
	"time"
)

// Budget describes the error-budget state of an SLO over a single rolling
// window. All ratios are expressed as fractions in the range [0, 1] unless
// otherwise noted.
type Budget struct {
	// Objective is the target success ratio, e.g. 0.999 for "99.9% of
	// requests succeed".
	Objective float64

	// Good and Total are the event counts measured over the rolling window.
	Good  float64
	Total float64

	// ErrorBudgetRatio is the fraction of events that are permitted to fail
	// while still meeting the objective, i.e. 1 - Objective.
	ErrorBudgetRatio float64

	// AllowedBadEvents is the absolute number of failures the budget permits
	// over the window: ErrorBudgetRatio * Total.
	AllowedBadEvents float64

	// ObservedBadEvents is Total - Good, clamped to be non-negative.
	ObservedBadEvents float64

	// ConsumedRatio is the fraction of the error budget that has been spent.
	// It can exceed 1.0 when the budget is exhausted (more failures than the
	// budget allowed).
	ConsumedRatio float64

	// RemainingRatio is 1 - ConsumedRatio, clamped at a lower bound of 0.
	// A value of 0 means the budget is fully exhausted.
	RemainingRatio float64

	// RemainingBadEvents is the absolute number of additional failures that
	// can still be absorbed without breaching the objective. It is clamped at
	// a lower bound of 0.
	RemainingBadEvents float64
}

// ComputeBudget derives the error-budget state from raw good/total counts and
// an objective. It is total and deterministic: degenerate inputs (zero total,
// good greater than total) are handled without panicking.
func ComputeBudget(objective, good, total float64) Budget {
	errorBudgetRatio := 1 - objective

	observedBad := total - good
	if observedBad < 0 {
		observedBad = 0
	}

	allowedBad := errorBudgetRatio * total

	b := Budget{
		Objective:         objective,
		Good:              good,
		Total:             total,
		ErrorBudgetRatio:  errorBudgetRatio,
		AllowedBadEvents:  allowedBad,
		ObservedBadEvents: observedBad,
	}

	// With no traffic there is nothing to fail, so the budget is fully intact.
	if total <= 0 {
		b.ConsumedRatio = 0
		b.RemainingRatio = 1
		b.RemainingBadEvents = 0
		return b
	}

	// A perfect objective (1.0) leaves a zero budget; any failure exhausts it.
	if allowedBad <= 0 {
		if observedBad > 0 {
			b.ConsumedRatio = observedBad
			b.RemainingRatio = 0
		} else {
			b.ConsumedRatio = 0
			b.RemainingRatio = 1
		}
		b.RemainingBadEvents = 0
		return b
	}

	b.ConsumedRatio = observedBad / allowedBad
	remaining := 1 - b.ConsumedRatio
	if remaining < 0 {
		remaining = 0
	}
	b.RemainingRatio = remaining

	remainingBad := allowedBad - observedBad
	if remainingBad < 0 {
		remainingBad = 0
	}
	b.RemainingBadEvents = remainingBad

	return b
}

// Exhausted reports whether the error budget has been entirely consumed.
func (b Budget) Exhausted() bool {
	return b.RemainingRatio <= 0
}

// BurnRate returns the failure ratio measured over a window relative to the
// error budget. A burn rate of 1.0 means the budget is being spent at exactly
// the rate that would exhaust it over the full SLO window; a burn rate of 14.4
// means it is being spent 14.4x as fast.
//
// good and total are the counts over the (typically short) burn window.
func BurnRate(objective, good, total float64) float64 {
	errorBudgetRatio := 1 - objective
	if total <= 0 || errorBudgetRatio <= 0 {
		return 0
	}
	bad := total - good
	if bad < 0 {
		bad = 0
	}
	failureRatio := bad / total
	return failureRatio / errorBudgetRatio
}

// Window pairs a duration with a burn-rate threshold. A window "trips" when the
// burn rate measured over Duration meets or exceeds Threshold.
type Window struct {
	Duration  time.Duration
	Threshold float64
}

// String renders the window for diagnostics.
func (w Window) String() string {
	return fmt.Sprintf("%s@%.1fx", w.Duration, w.Threshold)
}
