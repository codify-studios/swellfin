package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

type Options struct {
	Level  string
	Format string
}

func New(
	writer io.Writer,
	options Options,
) (*slog.Logger, error) {
	var level slog.Level

	switch strings.ToLower(strings.TrimSpace(options.Level)) {
	case "", "info":
		level = slog.LevelInfo
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		return nil, fmt.Errorf(
			"unsupported log level: %q",
			options.Level,
		)
	}

	handlerOptions := &slog.HandlerOptions{
		Level: level,
	}

	var handler slog.Handler

	switch strings.ToLower(strings.TrimSpace(options.Format)) {
	case "", "text":
		handler = slog.NewTextHandler(
			writer,
			handlerOptions,
		)

	case "json":
		handler = slog.NewJSONHandler(
			writer,
			handlerOptions,
		)

	default:
		return nil, fmt.Errorf(
			"unsupported log format: %q",
			options.Format,
		)
	}

	return slog.New(contextHandler{
		Handler: handler,
	}), nil
}
