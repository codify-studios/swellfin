package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/database"
)

func NewSetupCommand() *cobra.Command {
	var input auth.SetupInput

	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Initialize swellfin and create the first workspace owner",
		Args:  cobra.NoArgs,

		RunE: func(cmd *cobra.Command, args []string) error {
			fd := int(os.Stdin.Fd())

			if !term.IsTerminal(fd) {
				return errors.New("setup requires an interactive terminal")
			}

			fmt.Fprint(cmd.ErrOrStderr(), "Password: ")

			password, err := term.ReadPassword(fd)
			fmt.Fprintln(cmd.ErrOrStderr())

			if err != nil {
				return err
			}
			defer clear(password)

			fmt.Fprint(cmd.ErrOrStderr(), "Confirm password: ")

			confirmation, err := term.ReadPassword(fd)
			fmt.Fprintln(cmd.ErrOrStderr())

			if err != nil {
				return err
			}
			defer clear(confirmation)

			if !bytes.Equal(password, confirmation) {
				return errors.New("passwords do not match")
			}

			input.Password = string(password)
			defer func() { input.Password = "" }()

			cfg, err := config.Load()
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(
				cmd.Context(),
				30*time.Second,
			)
			defer cancel()

			store, err := database.Open(ctx, cfg.DatabaseURL)
			if err != nil {
				return err
			}
			defer store.Close()

			if err := auth.Setup(ctx, store.Client, input); err != nil {
				return err
			}

			fmt.Fprintln(cmd.OutOrStdout(), "swellfin successfully initialized")
			fmt.Fprintln(cmd.OutOrStdout(), "Workspace owner created")

			return nil
		},
	}

	cmd.Flags().StringVar(
		&input.Email, "email", "", "Owner email address",
	)

	cmd.Flags().StringVar(
		&input.DisplayName, "name", "", "Owner display name",
	)

	cmd.Flags().StringVar(
		&input.WorkspaceName, "workspace", "Default", "Workspace name",
	)

	cmd.Flags().StringVar(
		&input.WorkspaceSlug, "slug", "default", "Workspace slug",
	)

	_ = cmd.MarkFlagRequired("email")
	_ = cmd.MarkFlagRequired("name")

	return cmd
}
