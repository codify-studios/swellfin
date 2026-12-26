package cli

import (
	"crypto/sha256"
	"crypto/x509"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func NewAgentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Manage deployment agent infrastructure",
	}

	cmd.AddCommand(
		newAgentCACommand(),
	)

	return cmd
}

func newAgentCACommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ca",
		Short: "Manage the agent certificate authority",
	}

	cmd.AddCommand(
		newAgentCAInitCommand(),
		newAgentCAInspectCommand(),
	)

	return cmd
}

func newAgentCAInitCommand() *cobra.Command {
	var path string

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a dedicated agent certificate authority",
		Args:  cobra.NoArgs,

		RunE: func(cmd *cobra.Command, _ []string) error {
			authority, err := agentpki.InitAuthorityFile(path)
			if err != nil {
				return err
			}

			return printAgentCAInfo(
				cmd,
				authority,
				"Agent certificate authority created",
			)
		},
	}

	cmd.Flags().StringVar(
		&path,
		"file",
		"",
		"Absolute path to the new authority file",
	)

	_ = cmd.MarkFlagRequired("file")

	return cmd
}

func newAgentCAInspectCommand() *cobra.Command {
	var path string

	cmd := &cobra.Command{
		Use:   "inspect",
		Short: "Inspect an existing agent certificate authority",
		Args:  cobra.NoArgs,

		RunE: func(cmd *cobra.Command, _ []string) error {
			authority, err := agentpki.LoadAuthorityFile(path)
			if err != nil {
				return err
			}

			return printAgentCAInfo(
				cmd,
				authority,
				"Agent certificate authority",
			)
		},
	}

	cmd.Flags().StringVar(
		&path,
		"file",
		"",
		"Absolute path to the existing authority file",
	)

	_ = cmd.MarkFlagRequired("file")

	return cmd
}

func printAgentCAInfo(
	cmd *cobra.Command,
	authority *agentpki.Authority,
	heading string,
) error {
	der := authority.CertificateDER()

	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return agentpki.ErrInvalidAuthority
	}

	fingerprint := sha256.Sum256(der)

	_, err = fmt.Fprintf(
		cmd.OutOrStdout(),
		"%s\nSHA-256 fingerprint: %x\nValid until: %s\n",
		heading,
		fingerprint,
		certificate.NotAfter.UTC().Format(time.RFC3339),
	)

	return err
}
