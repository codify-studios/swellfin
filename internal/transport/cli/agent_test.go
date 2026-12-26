package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func executeAgentCommand(
	args ...string,
) (string, error) {
	var output bytes.Buffer

	cmd := NewAgentCommand()

	cmd.SilenceUsage = true
	cmd.SilenceErrors = true

	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs(args)

	err := cmd.Execute()

	return output.String(), err
}

func TestAgentCACLI(t *testing.T) {
	directory := t.TempDir()

	if err := os.Chmod(
		directory,
		0o700,
	); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(
		directory,
		"agent-ca.pem",
	)

	t.Log("initializing agent CA through CLI")

	output, err := executeAgentCommand(
		"ca",
		"init",
		"--file",
		path,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		output,
		"Agent certificate authority created",
	) {
		t.Fatal("missing initialization confirmation")
	}

	authority, err := agentpki.LoadAuthorityFile(path)
	if err != nil {
		t.Fatal(err)
	}

	fingerprint := sha256.Sum256(
		authority.CertificateDER(),
	)

	expectedFingerprint := fmt.Sprintf(
		"SHA-256 fingerprint: %x",
		fingerprint,
	)

	if !strings.Contains(
		output,
		expectedFingerprint,
	) {
		t.Fatal("unexpected certificate fingerprint")
	}

	if !strings.Contains(output, "Valid until:") {
		t.Fatal("missing expiration information")
	}

	t.Log("inspecting existing agent CA")

	inspection, err := executeAgentCommand(
		"ca",
		"inspect",
		"--file",
		path,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		inspection,
		expectedFingerprint,
	) {
		t.Fatal("inspection returned a different authority")
	}

	t.Log("verifying private key redaction")

	fileData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(fileData)

	_, rest := pem.Decode(fileData)
	keyBlock, _ := pem.Decode(rest)

	if keyBlock == nil ||
		keyBlock.Type != "PRIVATE KEY" {
		t.Fatal("expected stored private key")
	}
	defer clear(keyBlock.Bytes)

	encodedKey := base64.StdEncoding.EncodeToString(
		keyBlock.Bytes,
	)

	for _, result := range []string{
		output,
		inspection,
	} {
		if strings.Contains(result, "PRIVATE KEY") ||
			strings.Contains(result, encodedKey) {
			t.Fatal("private key exposed through CLI")
		}
	}

	t.Log("preventing accidental CA replacement")

	_, err = executeAgentCommand(
		"ca",
		"init",
		"--file",
		path,
	)

	if !errors.Is(
		err,
		agentpki.ErrAuthorityFileExists,
	) {
		t.Fatalf(
			"expected file exists error, got %v",
			err,
		)
	}

	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(current)

	if !bytes.Equal(fileData, current) {
		t.Fatal("existing authority was modified")
	}
}

func TestAgentCACLIValidation(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "missing initialization file",
			args: []string{
				"ca",
				"init",
			},
		},
		{
			name: "missing inspection file",
			args: []string{
				"ca",
				"inspect",
			},
		},
		{
			name: "relative initialization path",
			args: []string{
				"ca",
				"init",
				"--file",
				"agent-ca.pem",
			},
		},
		{
			name: "relative inspection path",
			args: []string{
				"ca",
				"inspect",
				"--file",
				"agent-ca.pem",
			},
		},
		{
			name: "unexpected positional argument",
			args: []string{
				"ca",
				"init",
				"unexpected",
				"--file",
				"/unused.pem",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := executeAgentCommand(
				tt.args...,
			)

			if err == nil {
				t.Fatal("invalid command was accepted")
			}
		})
	}
}
