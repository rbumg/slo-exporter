package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Duration is a time.Duration that unmarshals from a YAML string and extends
// Go's duration syntax with a "d" (24-hour day) unit, so windows like "30d"
// can be written naturally. Standard units (h, m, s, ms, ...) are also
// accepted, including in combination (e.g. "1d12h").
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler.
func (d *Duration) UnmarshalYAML(unmarshal func(any) error) error {
	var s string
	if err := unmarshal(&s); err != nil {
		return err
	}
	parsed, err := ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(parsed)
	return nil
}

// String renders the duration using the standard library formatting.
func (d Duration) String() string {
	return time.Duration(d).String()
}

// ParseDuration parses a duration string with optional leading day components.
// It accepts a "d" unit for days and otherwise defers to time.ParseDuration.
// Examples: "30d", "1d12h", "90m", "1h30m".
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty duration")
	}

	// Split off a leading "<n>d" day component if present, then let the
	// standard parser handle the remainder.
	var total time.Duration
	rest := s
	if i := strings.IndexByte(s, 'd'); i >= 0 {
		dayPart := s[:i]
		days, err := strconv.ParseFloat(dayPart, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid day component %q in duration %q: %w", dayPart, s, err)
		}
		total += time.Duration(days * float64(24*time.Hour))
		rest = s[i+1:]
	}

	rest = strings.TrimSpace(rest)
	if rest != "" {
		sub, err := time.ParseDuration(rest)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q: %w", s, err)
		}
		total += sub
	}

	if total <= 0 {
		return 0, fmt.Errorf("duration must be positive: %q", s)
	}
	return total, nil
}
