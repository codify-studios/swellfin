package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func NewSecretsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secrets",
		Short: "Manage secret encryption infrastructure",
	}

	cmd.AddCommand(
		newKeyringCommand(),
		newSecretRewrapCommand(),
	)

	return cmd
}

func newKeyringCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keyring",
		Short: "Manage local encryption keyrings",
	}

	cmd.AddCommand(
		newKeyringInitCommand(),
		newKeyringStageCommand(),
		newKeyringActivateCommand(),
		newKeyringStatusCommand(),
	)

	return cmd
}

func newKeyringInitCommand() *cobra.Command {
	var path string
	var keyID string

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a new local encryption keyring",
		Args:  cobra.NoArgs,

		RunE: func(
			cmd *cobra.Command,
			_ []string,
		) error {
			if err := encryption.CreateKeyring(
				path,
				keyID,
			); err != nil {
				return err
			}

			fmt.Fprintln(
				cmd.OutOrStdout(),
				"Encryption keyring created",
			)

			fmt.Fprintln(
				cmd.OutOrStdout(),
				"Active key version: 1",
			)

			return nil
		},
	}

	cmd.Flags().StringVar(
		&path,
		"file",
		"",
		"Destination keyring file",
	)

	cmd.Flags().StringVar(
		&keyID,
		"key-id",
		"swellfin",
		"Stable keyring identifier",
	)

	_ = cmd.MarkFlagRequired("file")

	return cmd
}

func newKeyringStageCommand() *cobra.Command {
	var source string
	var destination string

	cmd := &cobra.Command{
		Use:   "stage",
		Short: "Generate a new inactive encryption key version",
		Args:  cobra.NoArgs,

		RunE: func(
			cmd *cobra.Command,
			_ []string,
		) error {
			version, err := encryption.StageKeyringVersion(
				source,
				destination,
			)
			if err != nil {
				return err
			}

			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Staged key version: %d\n",
				version,
			)

			fmt.Fprintln(
				cmd.OutOrStdout(),
				"Active key version remains unchanged",
			)

			fmt.Fprintln(
				cmd.OutOrStdout(),
				"Original keyring remains unchanged",
			)

			return nil
		},
	}

	cmd.Flags().StringVar(
		&source,
		"source",
		"",
		"Existing keyring file",
	)

	cmd.Flags().StringVar(
		&destination,
		"output",
		"",
		"Destination staged keyring file",
	)

	_ = cmd.MarkFlagRequired("source")
	_ = cmd.MarkFlagRequired("output")

	return cmd
}

func newKeyringActivateCommand() *cobra.Command {
	var source string
	var destination string
	var version uint32

	cmd := &cobra.Command{
		Use:   "activate",
		Short: "Prepare a keyring with a newer active key version",
		Args:  cobra.NoArgs,

		RunE: func(
			cmd *cobra.Command,
			_ []string,
		) error {
			if err := encryption.ActivateKeyringVersion(
				source,
				destination,
				version,
			); err != nil {
				return err
			}

			fmt.Fprintf(
				cmd.OutOrStdout(),
				"Prepared active key version: %d\n",
				version,
			)

			fmt.Fprintln(
				cmd.OutOrStdout(),
				"Previous key versions retained",
			)

			fmt.Fprintln(
				cmd.OutOrStdout(),
				"Deploy the prepared keyring to the application instances",
			)

			return nil
		},
	}

	cmd.Flags().StringVar(
		&source,
		"source",
		"",
		"Existing staged keyring file",
	)

	cmd.Flags().StringVar(
		&destination,
		"output",
		"",
		"Destination activated keyring file",
	)

	cmd.Flags().Uint32Var(
		&version,
		"version",
		0,
		"Key version to activate",
	)

	_ = cmd.MarkFlagRequired("source")
	_ = cmd.MarkFlagRequired("output")
	_ = cmd.MarkFlagRequired("version")

	return cmd
}
