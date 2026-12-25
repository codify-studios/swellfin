package cli

import (
	"context"
	"errors"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/modules/secrets"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/security/keyproviders"
)

const (
	defaultSecretMaintenanceTimeout = 5 * time.Minute
	maxSecretMaintenanceTimeout     = time.Hour
)

func newKeyringStatusCommand() *cobra.Command {
	var workspace string

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show persisted secret key references",
		Args:  cobra.NoArgs,

		RunE: func(
			cmd *cobra.Command,
			_ []string,
		) error {
			workspaceID := uuid.Nil

			if cmd.Flags().Changed("workspace") {
				var err error

				workspaceID, err = parseMaintenanceWorkspace(
					workspace,
				)
				if err != nil {
					return err
				}
			}

			cfg, err := config.LoadSecretMaintenance()
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(
				cmd.Context(),
				30*time.Second,
			)
			defer cancel()

			store, err := database.Open(
				ctx,
				cfg.DatabaseURL,
			)
			if err != nil {
				return errors.New(
					"could not connect to maintenance database",
				)
			}

			defer store.Close()

			// Status only requires database metadata.
			// Encryption providers are deliberately not initialized.
			maintenance := secrets.NewMaintenanceService(
				store.Client,
				nil,
			)

			usage, err := maintenance.KeyUsage(
				ctx,
				workspaceID,
			)
			if err != nil {
				return err
			}

			if len(usage) == 0 {
				fmt.Fprintln(
					cmd.OutOrStdout(),
					"No persisted secret key references.",
				)

				return nil
			}

			writer := tabwriter.NewWriter(
				cmd.OutOrStdout(),
				0,
				4,
				2,
				' ',
				0,
			)

			fmt.Fprintln(
				writer,
				"PROVIDER\tKEY ID\tKEY VERSION\tREFERENCES",
			)

			for _, item := range usage {
				fmt.Fprintf(
					writer,
					"%q\t%q\t%d\t%d\n",
					item.Provider,
					item.KeyID,
					item.KeyVersion,
					item.References,
				)
			}

			return writer.Flush()
		},
	}

	cmd.Flags().StringVar(
		&workspace,
		"workspace",
		"",
		"Workspace UUID; defaults to all workspaces",
	)

	return cmd
}

func newSecretRewrapCommand() *cobra.Command {
	var selection secrets.KeySelection

	var workspace string
	var allWorkspaces bool
	var apply bool
	var limit int
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "rewrap",
		Short: "Migrate historical secret wrapping keys",
		Long: `Rewrap a bounded batch of secret versions matching an exact
source provider, key identifier and key version.

The default mode is a dry run. Apply changes explicitly with --apply.

Each successfully migrated version is independently committed together
with its audit event. Interrupted batches can be safely resumed.`,
		Args: cobra.NoArgs,

		RunE: func(
			cmd *cobra.Command,
			_ []string,
		) error {
			if allWorkspaces &&
				cmd.Flags().Changed("workspace") {
				return errors.New(
					"--workspace and --all-workspaces are mutually exclusive",
				)
			}

			if !allWorkspaces &&
				!cmd.Flags().Changed("workspace") {
				return errors.New(
					"select --workspace or --all-workspaces",
				)
			}

			selection.WorkspaceID = uuid.Nil

			if !allWorkspaces {
				var err error

				selection.WorkspaceID, err = parseMaintenanceWorkspace(workspace)
				if err != nil {
					return err
				}
			}

			if err := selection.Validate(); err != nil {
				return err
			}

			if limit <= 0 ||
				limit > secrets.MaxRewrapBatchSize {
				return fmt.Errorf(
					"batch limit must be between 1 and %d",
					secrets.MaxRewrapBatchSize,
				)
			}

			if timeout <= 0 ||
				timeout > maxSecretMaintenanceTimeout {
				return errors.New(
					"timeout must be positive and at most one hour",
				)
			}

			cfg, err := config.LoadSecretMaintenance()
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(
				cmd.Context(),
				timeout,
			)
			defer cancel()

			store, err := database.Open(
				ctx,
				cfg.DatabaseURL,
			)
			if err != nil {
				return errors.New(
					"could not connect to maintenance database",
				)
			}

			defer store.Close()

			observer := secrets.NewMaintenanceService(
				store.Client,
				nil,
			)

			count, err := observer.CountKeyReferences(
				ctx,
				selection,
			)
			if err != nil {
				return err
			}

			output := cmd.OutOrStdout()

			fmt.Fprintf(
				output,
				"Source provider: %q\n",
				selection.Provider,
			)

			fmt.Fprintf(
				output,
				"Source key ID: %q\n",
				selection.KeyID,
			)

			fmt.Fprintf(
				output,
				"Source key version: %d\n",
				selection.KeyVersion,
			)

			if allWorkspaces {
				fmt.Fprintln(
					output,
					"Scope: all workspaces",
				)
			} else {
				fmt.Fprintf(
					output,
					"Workspace: %s\n",
					selection.WorkspaceID.String(),
				)
			}

			fmt.Fprintf(
				output,
				"Matching secret versions: %d\n",
				count,
			)

			fmt.Fprintf(
				output,
				"Batch limit: %d\n",
				limit,
			)

			if !apply {
				fmt.Fprintln(
					output,
					"Dry run: no data changed.",
				)

				fmt.Fprintln(
					output,
					"Use --apply to migrate the selected versions.",
				)

				return nil
			}

			if count == 0 {
				fmt.Fprintln(
					output,
					"No matching versions to migrate.",
				)

				return nil
			}

			// Initialize providers only when applying changes.
			cryptoService, cleanup, err := keyproviders.Open(
				ctx,
				cfg.Secrets,
			)
			if err != nil {
				return err
			}

			defer cleanup()

			maintenance := secrets.NewMaintenanceService(
				store.Client,
				cryptoService,
			)

			result, err := maintenance.RewrapBatch(
				ctx,
				selection,
				limit,
			)

			fmt.Fprintf(
				output,
				"Selected: %d\n",
				result.Selected,
			)

			fmt.Fprintf(
				output,
				"Changed: %d\n",
				result.Changed,
			)

			fmt.Fprintf(
				output,
				"Unchanged: %d\n",
				result.Unchanged,
			)

			if result.RemainingKnown {
				fmt.Fprintf(
					output,
					"Remaining references: %d\n",
					result.Remaining,
				)
			} else {
				fmt.Fprintln(
					output,
					"Remaining references: unknown",
				)
			}

			if err != nil {
				return fmt.Errorf(
					"rewrap batch interrupted; committed changes were retained: %w",
					err,
				)
			}

			if result.Remaining > 0 {
				if result.Changed == 0 {
					return errors.New(
						"no selected versions changed; verify the active encryption key",
					)
				}

				fmt.Fprintln(
					output,
					"Repeat this command to process the remaining references.",
				)
			} else {
				fmt.Fprintln(
					output,
					"No remaining references to the selected source key in this scope.",
				)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(
		&selection.Provider,
		"from-provider",
		"",
		"Exact source key provider",
	)

	cmd.Flags().StringVar(
		&selection.KeyID,
		"from-key-id",
		"",
		"Exact source key identifier",
	)

	cmd.Flags().Uint32Var(
		&selection.KeyVersion,
		"from-version",
		0,
		"Exact source wrapping key version",
	)

	cmd.Flags().StringVar(
		&workspace,
		"workspace",
		"",
		"Restrict migration to a workspace UUID",
	)

	cmd.Flags().BoolVar(
		&allWorkspaces,
		"all-workspaces",
		false,
		"Explicitly select every workspace",
	)

	cmd.Flags().BoolVar(
		&apply,
		"apply",
		false,
		"Apply changes instead of performing a dry run",
	)

	cmd.Flags().IntVar(
		&limit,
		"limit",
		secrets.DefaultRewrapBatchSize,
		"Maximum number of versions processed per invocation",
	)

	cmd.Flags().DurationVar(
		&timeout,
		"timeout",
		defaultSecretMaintenanceTimeout,
		"Maximum duration of the maintenance operation",
	)

	_ = cmd.MarkFlagRequired("from-provider")
	_ = cmd.MarkFlagRequired("from-key-id")
	_ = cmd.MarkFlagRequired("from-version")

	return cmd
}

func parseMaintenanceWorkspace(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)

	if err != nil || id == uuid.Nil {
		return uuid.Nil, errors.New(
			"invalid workspace ID",
		)
	}

	return id, nil
}
