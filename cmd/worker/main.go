package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/codify-studios/swellfin/internal/bootstrap"
	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func main() {
	if err := run(); err != nil {
		slog.Error(
			"swellfin worker failed",
			"error", err,
		)

		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadWorker()
	if err != nil {
		return err
	}

	logger, err := logging.New(
		os.Stderr,
		logging.Options{
			Level:  cfg.Logging.Level,
			Format: cfg.Logging.Format,
		},
	)
	if err != nil {
		return fmt.Errorf(
			"logging initialization failed: %w",
			err,
		)
	}

	slog.SetDefault(
		logger.With(
			"service", "swellfin",
			"process", "worker",
		),
	)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	return bootstrap.RunWorker(ctx, cfg)
}
