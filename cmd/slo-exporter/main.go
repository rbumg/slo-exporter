// Command slo-exporter queries Prometheus for the good/total event counts that
// back a set of SLOs, computes error-budget consumption and multi-window burn
// rates, and exposes the results as Prometheus metrics.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/rbumg/slo-exporter/internal/config"
	"github.com/rbumg/slo-exporter/internal/exporter"
	"github.com/rbumg/slo-exporter/internal/promclient"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "slo-exporter:", err)
		os.Exit(1)
	}
}

// flags holds the resolved configuration from command-line flags and the
// environment.
type flags struct {
	configPath string
	promURL    string
	listenAddr string
	interval   time.Duration
	timeout    time.Duration
	logLevel   string
}

func parseFlags(args []string) (flags, error) {
	fs := flag.NewFlagSet("slo-exporter", flag.ContinueOnError)
	var f flags
	fs.StringVar(&f.configPath, "config", env("SLO_CONFIG", "slos.yaml"), "path to the SLO definitions YAML file")
	fs.StringVar(&f.promURL, "prometheus-url", env("SLO_PROMETHEUS_URL", "http://localhost:9090"), "base URL of the Prometheus server to query")
	fs.StringVar(&f.listenAddr, "listen-addr", env("SLO_LISTEN_ADDR", ":9888"), "address to serve /metrics and /healthz on")
	fs.StringVar(&f.logLevel, "log-level", env("SLO_LOG_LEVEL", "info"), "log level: debug, info, warn, error")

	defInterval := envDuration("SLO_REFRESH_INTERVAL", 30*time.Second)
	defTimeout := envDuration("SLO_QUERY_TIMEOUT", 0)
	fs.DurationVar(&f.interval, "refresh-interval", defInterval, "how often to query Prometheus and recompute SLOs")
	fs.DurationVar(&f.timeout, "query-timeout", defTimeout, "timeout for a single refresh's queries (defaults to the refresh interval)")

	if err := fs.Parse(args); err != nil {
		return flags{}, err
	}
	if f.interval <= 0 {
		return flags{}, fmt.Errorf("refresh-interval must be positive")
	}
	return f, nil
}

func run() error {
	f, err := parseFlags(os.Args[1:])
	if err != nil {
		return err
	}

	logger := newLogger(f.logLevel)
	slog.SetDefault(logger)

	cfg, err := config.Load(f.configPath)
	if err != nil {
		return err
	}
	logger.Info("loaded config", "path", f.configPath, "slos", len(cfg.SLOs))

	api, err := promclient.New(f.promURL)
	if err != nil {
		return err
	}

	store := exporter.NewStore()
	eval := exporter.NewEvaluator(api, cfg.SLOs, nil, logger)
	exp := exporter.New(eval, store, exporter.Options{
		Interval:     f.interval,
		QueryTimeout: f.timeout,
		Logger:       logger,
	})

	reg := prometheus.NewRegistry()
	reg.MustRegister(exporter.NewCollector(store))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go exp.Run(ctx)

	srv := &http.Server{
		Addr:              f.listenAddr,
		Handler:           exporter.Handler(reg),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", f.listenAddr, "prometheus", f.promURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down")
	case err := <-errCh:
		stop()
		return fmt.Errorf("http server: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("server shutdown: %w", err)
	}
	return nil
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
