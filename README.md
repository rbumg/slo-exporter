# slo-exporter

A Prometheus exporter for SLO error budgets and multi-window, multi-burn-rate
alerting.

You define service-level objectives in YAML — a service, an objective such as
99.9%, a rolling compliance window such as 30d, and the PromQL queries that count
"good" and "total" events. `slo-exporter` periodically queries Prometheus,
computes how much error budget remains and how fast it is burning across several
time windows, and re-exposes the results as Prometheus metrics plus a
ready-to-route alert-condition gauge.

It does the burn-rate arithmetic once, in one place, so your alerting rules stay
small and your dashboards read directly from `slo_*` series.

## Contents

- [Concepts](#concepts)
- [How burn-rate alerting works](#how-burn-rate-alerting-works)
- [Defining an SLO](#defining-an-slo)
- [Exported metrics](#exported-metrics)
- [Example alerts](#example-alerts)
- [Running](#running)
- [Configuration](#configuration)
- [Development](#development)
- [Scope and limitations](#scope-and-limitations)

## Concepts

An **SLO** (service-level objective) is a target for some measurable quality of
service, e.g. "99.9% of HTTP requests succeed over any 30-day window".

The **error budget** is the complement of the objective: at 99.9% you are
allowed to fail 0.1% of events. Over a window with `N` total events, the budget
is `(1 - objective) * N` permitted failures. Spending that budget is normal;
the question SRE practice asks is whether you are spending it slowly enough to
last the window.

The **burn rate** is how fast the budget is being consumed, expressed as a
multiple of the sustainable rate. A burn rate of `1` means you will exactly
exhaust the budget at the end of the window; a burn rate of `14.4` means you
would exhaust a 30-day budget in roughly two days if it continued.

Concretely, for a window:

```
failure_ratio = bad_events / total_events
burn_rate     = failure_ratio / (1 - objective)
```

## How burn-rate alerting works

Alerting on a single short window is twitchy (false pages on brief blips);
alerting on a single long window is slow to fire and slow to resolve. The
[Google SRE Workbook](https://sre.google/workbook/alerting-on-slos/) recommends
combining a **long** and a **short** window per severity: the alert fires only
when *both* windows exceed the burn-rate threshold. The long window confirms the
burn is sustained; the short window lets the alert clear quickly once the
incident is over.

`slo-exporter` ships the canonical four-tier policy, sized for a 30-day window:

| Severity | Long / short windows | Burn rate | Budget consumed if sustained |
| -------- | -------------------- | --------- | ---------------------------- |
| page     | 1h / 5m              | 14.4x     | ~2% of the 30d budget        |
| page     | 6h / 30m             | 6x        | ~5% of the 30d budget        |
| ticket   | 1d / 2h              | 3x        | ~10% of the 30d budget       |
| ticket   | 3d / 6h              | 1x        | ~10% of the 30d budget       |

The exporter evaluates these tiers in order of severity and publishes the
result as `slo_alert_firing{severity="page|ticket"}`. The highest-severity tier
that trips wins. (This default policy is currently fixed in code; making it
configurable per SLO is a planned enhancement — see
[Scope and limitations](#scope-and-limitations).)

## Defining an SLO

SLOs live in a YAML file (default `slos.yaml`):

```yaml
slos:
  - name: checkout-availability
    service: checkout
    objective: 0.999          # 99.9% success
    window: 30d               # rolling compliance window
    good_query: |
      sum(increase(http_requests_total{job="checkout", code!~"5.."}[window]))
    total_query: |
      sum(increase(http_requests_total{job="checkout"}[window]))
```

Fields:

| Field         | Meaning                                                              |
| ------------- | ------------------------------------------------------------------- |
| `name`        | Unique identifier, used as the `slo` metric label.                  |
| `service`     | Owning service, used as the `service` metric label.                 |
| `objective`   | Target success ratio, a fraction in the open interval `(0, 1)`.     |
| `window`      | Rolling compliance window. Supports a `d` (day) unit, e.g. `30d`, `1d12h`. |
| `good_query`  | PromQL returning a scalar count of good events over a range.        |
| `total_query` | PromQL returning a scalar count of total events over a range.       |

The literal substring `[window]` in each query is replaced with the concrete
range before every query — `[5m]`, `[1h]`, `[30d]`, and so on. The exporter
issues each query once per distinct window it needs (the SLO window plus the
seven burn windows from the alert policy). Write your queries so that, for a
given range, they reduce to a single value. An instant query returning an empty
vector is treated as zero events; a query returning more than one series is an
error (aggregate it with `sum(...)`).

Validation runs at load time and fails fast with a clear message: objective must
be in `(0, 1)`, the window must be positive, queries must be non-empty, and
names must be unique.

## Exported metrics

Served on `/metrics`. All metrics are gauges labelled by `slo` and `service`.

| Metric                                | Extra labels | Description                                                                 |
| ------------------------------------- | ------------ | --------------------------------------------------------------------------- |
| `slo_objective`                       | —            | The configured objective as a success ratio.                                |
| `slo_error_budget_remaining_ratio`    | —            | Fraction of the error budget remaining over the SLO window, in `[0, 1]`.    |
| `slo_error_budget_remaining_events`   | —            | Absolute number of additional bad events the budget can still absorb.       |
| `slo_burn_rate`                       | `window`     | Burn rate per window, as a multiple of the sustainable rate.                |
| `slo_alert_firing`                    | `severity`   | `1` when a burn-rate alert of that severity is firing, else `0`.            |
| `slo_up`                              | —            | `1` when the SLO was evaluated successfully on the last refresh, else `0`.  |

When an evaluation fails (for example a Prometheus query errors), only `slo_up`
is emitted for that SLO, set to `0`. Stale or failed evaluations are never
published as if they were fresh budget data.

## Example alerts

Because the exporter has already made the multi-window decision, alerting rules
just route by severity. A complete set lives in
[`examples/prometheus-alerts.yaml`](examples/prometheus-alerts.yaml):

```yaml
groups:
  - name: slo-burn-rate
    rules:
      - alert: SLOErrorBudgetFastBurn
        expr: slo_alert_firing{severity="page"} == 1
        for: 2m
        labels:
          severity: page

      - alert: SLOErrorBudgetSlowBurn
        expr: slo_alert_firing{severity="ticket"} == 1
        for: 15m
        labels:
          severity: ticket
```

## Running

Build and run against a local Prometheus:

```sh
go build -o bin/slo-exporter ./cmd/slo-exporter
./bin/slo-exporter \
  --prometheus-url http://localhost:9090 \
  --config slos.yaml \
  --listen-addr :9888 \
  --refresh-interval 30s
```

Then scrape `http://localhost:9888/metrics`, or check liveness at
`http://localhost:9888/healthz`.

With Docker:

```sh
docker build -t slo-exporter .
docker run --rm -p 9888:9888 \
  -v "$PWD/slos.yaml:/slos.yaml:ro" \
  slo-exporter \
  --prometheus-url http://host.docker.internal:9090 \
  --config /slos.yaml
```

Scrape it from Prometheus:

```yaml
scrape_configs:
  - job_name: slo-exporter
    static_configs:
      - targets: ['slo-exporter:9888']
```

## Configuration

Every flag has an environment-variable equivalent; the flag takes precedence.

| Flag                 | Environment variable    | Default                  | Description                                              |
| -------------------- | ----------------------- | ------------------------ | -------------------------------------------------------- |
| `--config`           | `SLO_CONFIG`            | `slos.yaml`              | Path to the SLO definitions file.                        |
| `--prometheus-url`   | `SLO_PROMETHEUS_URL`    | `http://localhost:9090`  | Base URL of the Prometheus server to query.              |
| `--listen-addr`      | `SLO_LISTEN_ADDR`       | `:9888`                  | Address to serve `/metrics` and `/healthz` on.           |
| `--refresh-interval` | `SLO_REFRESH_INTERVAL`  | `30s`                    | How often to query Prometheus and recompute SLOs.        |
| `--query-timeout`    | `SLO_QUERY_TIMEOUT`     | refresh interval         | Timeout for a single refresh's queries.                  |
| `--log-level`        | `SLO_LOG_LEVEL`         | `info`                   | `debug`, `info`, `warn`, or `error`.                     |

Logging is structured (JSON, via `log/slog`) to stderr.

## Development

```sh
make build        # compile into ./bin
make test         # go test -race ./...
make cover        # tests with coverage summary
make vet          # go vet ./...
make fmt-check    # fail if anything is not gofmt-clean
make lint         # golangci-lint (must be installed)
make check        # fmt-check + vet + test
```

The repository is laid out so that the parts that are easy to get wrong are also
easy to test:

- `internal/slo` — the pure core. Error-budget accounting and the multi-window
  burn-rate decision are total, deterministic functions with no I/O, covered by
  table-driven unit tests.
- `internal/config` — YAML loading, the `d`-aware duration parser, and validation.
- `internal/promclient` — a small `PromAPI` interface over the official
  Prometheus client. Tests substitute an in-memory fake, so the full suite runs
  offline with no Prometheus.
- `internal/exporter` — the refresh loop, the result store, and the custom
  Prometheus collector.
- `cmd/slo-exporter` — flag/env wiring and HTTP serving.

The test suite requires no external services: `go test ./...` passes offline.

## Scope and limitations

- The four-tier burn-rate policy is the SRE Workbook default and is currently
  fixed in code. Per-SLO custom thresholds and windows are a natural next step
  but are not implemented yet.
- The exporter computes error budgets from the counts returned by your queries.
  Accuracy depends on those queries and on the retention of the underlying
  series over your SLO window; very long windows (e.g. 30d of `increase`) can be
  expensive in Prometheus, and a recording rule for the per-window good/total
  counts is often worthwhile.
- Burn windows are evaluated as instant queries at refresh time, so the
  exporter reflects the state of the world at its last successful scrape of
  Prometheus, not a continuous integral.
- There is no persistent state; all values are recomputed each refresh and held
  in memory.

## License

MIT. See [LICENSE](LICENSE).
