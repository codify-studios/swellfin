package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/transport/cli"
)

func main() {
	root := &cobra.Command{
		Use:               "swellfin",
		Short:             "swellfin administration CLI",
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: configureLogging,
	}

	root.AddCommand(
		cli.NewSetupCommand(),
		cli.NewSecretsCommand(),
		cli.NewJobsCommand(),
		cli.NewAgentCommand(),
	)

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func configureLogging(
	_ *cobra.Command,
	_ []string,
) error {
	cfg, err := config.LoadLogging()
	if err != nil {
		return err
	}

	logger, err := logging.New(
		os.Stderr,
		logging.Options{
			Level:  cfg.Level,
			Format: cfg.Format,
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
			"process", "cli",
		),
	)

	return nil
}
