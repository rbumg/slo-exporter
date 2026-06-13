// Package config loads and validates the YAML SLO definitions consumed by the
// exporter.
package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the top-level document: a list of SLO definitions.
type Config struct {
	SLOs []SLO `yaml:"slos"`
}

// SLO is a single service-level objective definition.
type SLO struct {
	// Name is a unique identifier for the SLO, used as a metric label.
	Name string `yaml:"name"`
	// Service is the owning service, used as a metric label.
	Service string `yaml:"service"`
	// Objective is the target success ratio as a fraction in the open
	// interval (0, 1), e.g. 0.999 for 99.9%.
	Objective float64 `yaml:"objective"`
	// Window is the rolling compliance window, e.g. 30d. It is parsed with
	// ParseDuration, which extends Go's syntax with a "d" (day) unit.
	Window Duration `yaml:"window"`
	// GoodQuery is a PromQL expression that returns the count of good events
	// over a window. The literal substring [window] is replaced with the
	// burn window before each query (e.g. [5m]).
	GoodQuery string `yaml:"good_query"`
	// TotalQuery is a PromQL expression that returns the count of total
	// events over a window, with the same [window] substitution.
	TotalQuery string `yaml:"total_query"`
}

// Load reads, parses, and validates a config file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return &c, nil
}

// Validate checks the config for structural and semantic errors, returning the
// first problem found with enough context to locate it.
func (c *Config) Validate() error {
	if len(c.SLOs) == 0 {
		return fmt.Errorf("no slos defined")
	}
	seen := make(map[string]struct{}, len(c.SLOs))
	for i, s := range c.SLOs {
		where := fmt.Sprintf("slos[%d]", i)
		if s.Name == "" {
			return fmt.Errorf("%s: name is required", where)
		}
		where = fmt.Sprintf("slos[%d] (%q)", i, s.Name)
		if _, dup := seen[s.Name]; dup {
			return fmt.Errorf("%s: duplicate name", where)
		}
		seen[s.Name] = struct{}{}
		if s.Service == "" {
			return fmt.Errorf("%s: service is required", where)
		}
		if s.Objective <= 0 || s.Objective >= 1 {
			return fmt.Errorf("%s: objective must be in the open interval (0, 1), got %g", where, s.Objective)
		}
		if time.Duration(s.Window) <= 0 {
			return fmt.Errorf("%s: window must be positive, got %s", where, time.Duration(s.Window))
		}
		if s.GoodQuery == "" {
			return fmt.Errorf("%s: good_query is required", where)
		}
		if s.TotalQuery == "" {
			return fmt.Errorf("%s: total_query is required", where)
		}
	}
	return nil
}
