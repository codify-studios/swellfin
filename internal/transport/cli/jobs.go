package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

func NewJobsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "jobs",
		Short: "Manage background job infrastructure",
	}

	cmd.AddCommand(
		newJobsMigrateCommand(),
	)

	return cmd
}

func newJobsMigrateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Apply pending River database migrations",
		Args:  cobra.NoArgs,

		RunE: func(cmd *cobra.Command, _ []string) error {
			databaseURL, err := config.LoadDatabaseURL()
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(
				cmd.Context(),
				5*time.Minute,
			)
			defer cancel()

			store, err := database.Open(ctx, databaseURL)
			if err != nil {
				return err
			}
			defer store.Close()

			applied, err := jobs.MigrateUp(
				ctx,
				store.SQLDB(),
			)
			if err != nil {
				return err
			}

			fmt.Fprintf(
				cmd.OutOrStdout(),
				"River migrations applied: %d\n",
				applied,
			)

			return nil
		},
	}
}
