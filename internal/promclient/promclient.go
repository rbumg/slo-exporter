// Package promclient defines a small interface over the Prometheus query API
// and provides an implementation backed by the official client library. The
// interface exists so that the exporter's refresh loop can be tested without a
// running Prometheus.
package promclient

import (
	"context"
	"fmt"
	"time"

	"github.com/prometheus/client_golang/api"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

// PromAPI is the subset of the Prometheus HTTP API that the exporter needs.
// It is intentionally narrow so that fakes are easy to write.
type PromAPI interface {
	// Query performs an instant query at time ts.
	Query(ctx context.Context, query string, ts time.Time) (model.Value, promv1.Warnings, error)
}

// Client is the production PromAPI implementation, wrapping the official
// prometheus/client_golang v1 API.
type Client struct {
	api promv1.API
}

// New constructs a Client targeting the Prometheus server at address (e.g.
// "http://localhost:9090").
func New(address string) (*Client, error) {
	c, err := api.NewClient(api.Config{Address: address})
	if err != nil {
		return nil, fmt.Errorf("create prometheus client for %q: %w", address, err)
	}
	return &Client{api: promv1.NewAPI(c)}, nil
}

// Query implements PromAPI.
func (c *Client) Query(ctx context.Context, query string, ts time.Time) (model.Value, promv1.Warnings, error) {
	return c.api.Query(ctx, query, ts)
}

// ScalarResult extracts a single scalar float from an instant-query result.
// It accepts either a Prometheus scalar or a vector with exactly one sample,
// which covers the shapes returned by typical good/total counting queries. An
// empty vector yields (0, nil), treating "no matching series" as zero events.
func ScalarResult(v model.Value) (float64, error) {
	switch val := v.(type) {
	case *model.Scalar:
		return float64(val.Value), nil
	case model.Vector:
		switch len(val) {
		case 0:
			return 0, nil
		case 1:
			return float64(val[0].Value), nil
		default:
			return 0, fmt.Errorf("expected a single result series, got %d; aggregate the query so it returns one value", len(val))
		}
	default:
		return 0, fmt.Errorf("expected scalar or vector result, got %s", v.Type())
	}
}
