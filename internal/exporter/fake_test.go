package exporter

import (
	"context"
	"fmt"
	"sync"
	"time"

	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

// fakeAPI is an in-memory promclient.PromAPI used by the exporter tests. It
// maps an exact query string to a scalar value, so tests can model the
// good/total counts for each window precisely. Queries with no mapping return
// an error unless errOnMissing is false, in which case they return 0.
type fakeAPI struct {
	mu       sync.Mutex
	values   map[string]float64
	calls    int
	failNext bool // when true, the next Query returns an error
}

func newFakeAPI() *fakeAPI {
	return &fakeAPI{values: make(map[string]float64)}
}

func (f *fakeAPI) set(query string, v float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[query] = v
}

func (f *fakeAPI) Query(_ context.Context, query string, _ time.Time) (model.Value, promv1.Warnings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failNext {
		f.failNext = false
		return nil, nil, fmt.Errorf("injected query failure")
	}
	v, ok := f.values[query]
	if !ok {
		return nil, nil, fmt.Errorf("fakeAPI: no value registered for query %q", query)
	}
	return &model.Scalar{Value: model.SampleValue(v)}, nil, nil
}

func (f *fakeAPI) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}
