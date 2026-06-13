package exporter

import (
	"io"
	"log/slog"
)

// discardLogger returns a slog.Logger that discards all output, keeping test
// runs quiet.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
