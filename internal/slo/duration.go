package slo

import "time"

// dur parses a Go duration string that is known to be valid at compile time
// (used only for the constant default alert windows). It panics on a malformed
// literal, which would be a programming error rather than a runtime condition.
func dur(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		panic("slo: invalid constant duration " + s + ": " + err.Error())
	}
	return d
}
