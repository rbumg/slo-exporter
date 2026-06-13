package slo

// Severity describes the urgency of a burn-rate alert. The zero value, None,
// means no alert should fire.
type Severity int

const (
	// None indicates the SLO is healthy and no alert should fire.
	None Severity = iota
	// Ticket indicates a slow burn: the budget is being consumed faster than
	// desired but slowly enough that a same-day ticket is the right response.
	Ticket
	// Page indicates a fast burn: the budget is being consumed quickly enough
	// that a human should be paged immediately.
	Page
)

// String returns the lower-case severity label used in metrics and logs.
func (s Severity) String() string {
	switch s {
	case Page:
		return "page"
	case Ticket:
		return "ticket"
	default:
		return "none"
	}
}

// BurnRateAlert is a multi-window, multi-burn-rate alert tier. It fires only
// when BOTH the long and short windows exceed the burn-rate threshold, which
// is the technique from the Google SRE Workbook for combining sensitivity
// (the short window resets quickly once the incident is over) with low false
// positives (the long window confirms the burn is sustained).
type BurnRateAlert struct {
	// Severity is reported when this tier fires.
	Severity Severity
	// Threshold is the burn-rate multiple that both windows must meet or
	// exceed.
	Threshold float64
	// LongWindow and ShortWindow are the two measurement windows. By
	// convention ShortWindow is LongWindow/12.
	LongWindow  Window
	ShortWindow Window
}

// DefaultBurnRateAlerts returns the canonical four-tier policy from the Google
// SRE Workbook, sized for a 30-day SLO window. Higher-severity tiers are
// listed first so that Evaluate can short-circuit on the most urgent match.
//
//	severity  long / short windows   burn rate   budget consumed if sustained
//	page      1h    / 5m             14.4x       2%  of 30d budget
//	page      6h    / 30m            6x          5%  of 30d budget
//	ticket    1d    / 2h             3x          10% of 30d budget
//	ticket    3d    / 6h             1x          10% of 30d budget
func DefaultBurnRateAlerts() []BurnRateAlert {
	return []BurnRateAlert{
		{
			Severity:    Page,
			Threshold:   14.4,
			LongWindow:  Window{Duration: dur("1h"), Threshold: 14.4},
			ShortWindow: Window{Duration: dur("5m"), Threshold: 14.4},
		},
		{
			Severity:    Page,
			Threshold:   6,
			LongWindow:  Window{Duration: dur("6h"), Threshold: 6},
			ShortWindow: Window{Duration: dur("30m"), Threshold: 6},
		},
		{
			Severity:    Ticket,
			Threshold:   3,
			LongWindow:  Window{Duration: dur("24h"), Threshold: 3},
			ShortWindow: Window{Duration: dur("2h"), Threshold: 3},
		},
		{
			Severity:    Ticket,
			Threshold:   1,
			LongWindow:  Window{Duration: dur("72h"), Threshold: 1},
			ShortWindow: Window{Duration: dur("6h"), Threshold: 1},
		},
	}
}

// WindowBurnRates holds the burn rate computed for each distinct window
// duration referenced by an alert policy. The key is the window duration
// rendered by time.Duration.String (e.g. "1h0m0s", "5m0s"), which is how
// callers should populate the map.
type WindowBurnRates map[string]float64

// AlertDecision is the outcome of evaluating an alert policy against a set of
// per-window burn rates.
type AlertDecision struct {
	// Firing is true when any tier tripped.
	Firing bool
	// Severity is the highest-severity tier that tripped, or None.
	Severity Severity
	// Tier is the alert definition that tripped, if any. It is the zero value
	// when nothing fired.
	Tier BurnRateAlert
}

// Evaluate applies the multi-window method to a set of measured burn rates.
// A tier fires only when the burn rate for both its long and short window
// durations is present and meets or exceeds the tier threshold. Tiers are
// evaluated in order, so callers should pass the most urgent tiers first
// (as DefaultBurnRateAlerts does) to have the highest severity win.
func Evaluate(alerts []BurnRateAlert, rates WindowBurnRates) AlertDecision {
	for _, a := range alerts {
		long, okLong := rates[a.LongWindow.Duration.String()]
		short, okShort := rates[a.ShortWindow.Duration.String()]
		if !okLong || !okShort {
			continue
		}
		if long >= a.LongWindow.Threshold && short >= a.ShortWindow.Threshold {
			return AlertDecision{Firing: true, Severity: a.Severity, Tier: a}
		}
	}
	return AlertDecision{Firing: false, Severity: None}
}

// WindowDurations returns the distinct set of window durations referenced by an
// alert policy. Callers use this to know which burn-rate queries to issue.
func WindowDurations(alerts []BurnRateAlert) []Window {
	seen := make(map[string]struct{})
	var out []Window
	for _, a := range alerts {
		for _, w := range []Window{a.LongWindow, a.ShortWindow} {
			key := w.Duration.String()
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, w)
		}
	}
	return out
}
