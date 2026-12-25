package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func executeSecretsCommand(
	args ...string,
) (string, error) {
	var output bytes.Buffer

	cmd := NewSecretsCommand()

	cmd.SetArgs(args)
	cmd.SetOut(&output)
	cmd.SetErr(&output)

	cmd.SilenceUsage = true
	cmd.SilenceErrors = true

	err := cmd.Execute()

	return output.String(), err
}

func TestSecretsKeyringCLI(t *testing.T) {
	directory := t.TempDir()

	initialPath := filepath.Join(
		directory,
		"keyring-initial.json",
	)

	stagedPath := filepath.Join(
		directory,
		"keyring-staged.json",
	)

	activePath := filepath.Join(
		directory,
		"keyring-active.json",
	)

	t.Log("initializing keyring through CLI")

	output, err := executeSecretsCommand(
		"keyring",
		"init",
		"--file", initialPath,
		"--key-id", "integration-test",
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		output,
		"Active key version: 1",
	) {
		t.Fatal("missing initialization confirmation")
	}

	verifyNoKeyMaterialInOutput(
		t,
		initialPath,
		output,
	)

	t.Log("rejecting existing destination")

	_, err = executeSecretsCommand(
		"keyring",
		"init",
		"--file", initialPath,
	)
	if !errors.Is(err, encryption.ErrKeyringExists) {
		t.Fatal("existing keyring was not protected")
	}

	initial, err := encryption.LoadLocalProvider(
		initialPath,
	)
	if err != nil {
		t.Fatal(err)
	}

	if initial.Ref().Provider != encryption.ProviderLocal ||
		initial.Ref().KeyID != "integration-test" {
		t.Fatal("unexpected keyring identity")
	}

	initialService, err := encryption.NewService(initial)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	binding := encryption.Binding{
		WorkspaceID: uuid.New(),
		SecretID:    uuid.New(),
		VersionID:   uuid.New(),
	}

	value := []byte("CLI rotation test")

	envelope, err := initialService.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("staging a new key through CLI")

	output, err = executeSecretsCommand(
		"keyring",
		"stage",
		"--source", initialPath,
		"--output", stagedPath,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		output,
		"Staged key version: 2",
	) {
		t.Fatal("missing staging confirmation")
	}

	verifyNoKeyMaterialInOutput(
		t,
		stagedPath,
		output,
	)

	t.Log("activating the staged version through CLI")

	output, err = executeSecretsCommand(
		"keyring",
		"activate",
		"--source", stagedPath,
		"--output", activePath,
		"--version", "2",
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		output,
		"Prepared active key version: 2",
	) {
		t.Fatal("missing activation confirmation")
	}

	verifyNoKeyMaterialInOutput(
		t,
		activePath,
		output,
	)

	active, err := encryption.LoadLocalProvider(
		activePath,
	)
	if err != nil {
		t.Fatal(err)
	}

	activeService, err := encryption.NewService(active)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("decrypting historical secrets after CLI rotation")

	got, err := activeService.Open(
		ctx,
		binding,
		envelope,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("historical secret cannot be opened", err)
	}
	clear(got)

	t.Log("rewrapping data with the new active key")

	updated, err := activeService.Rewrap(
		ctx,
		binding,
		envelope,
	)
	if err != nil {
		t.Fatal(err)
	}

	if updated.WrappedKey.Version != 2 {
		t.Fatal("unexpected wrapping key version")
	}

	if !bytes.Equal(
		updated.Ciphertext,
		envelope.Ciphertext,
	) {
		t.Fatal("encrypted secret value was modified")
	}

	t.Log("rejecting invalid activation version")

	_, err = executeSecretsCommand(
		"keyring",
		"activate",
		"--source", activePath,
		"--output", filepath.Join(
			directory,
			"invalid.json",
		),
		"--version", "99",
	)

	if !errors.Is(
		err,
		encryption.ErrInvalidKeyringVersion,
	) {
		t.Fatal("invalid activation version accepted")
	}
}

func TestSecretsKeyringCLIRequiredFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "missing initialization file",
			args: []string{
				"keyring",
				"init",
			},
		},
		{
			name: "missing staging source",
			args: []string{
				"keyring",
				"stage",
				"--output",
				"unused.json",
			},
		},
		{
			name: "missing staging output",
			args: []string{
				"keyring",
				"stage",
				"--source",
				"unused.json",
			},
		},
		{
			name: "missing activation version",
			args: []string{
				"keyring",
				"activate",
				"--source",
				"unused.json",
				"--output",
				"unused-active.json",
			},
		},
		{
			name: "unexpected positional argument",
			args: []string{
				"keyring",
				"init",
				"unexpected",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := executeSecretsCommand(
				test.args...,
			)

			if err == nil {
				t.Fatal("invalid CLI request accepted")
			}
		})
	}
}

func verifyNoKeyMaterialInOutput(
	t *testing.T,
	path string,
	output string,
) {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)

	var keyring encryption.Keyring

	if err := json.Unmarshal(
		data,
		&keyring,
	); err != nil {
		t.Fatal(err)
	}

	if len(keyring.Keys) == 0 {
		t.Fatal("keyring does not contain any keys")
	}

	for _, entry := range keyring.Keys {
		if entry.Key == "" {
			t.Fatal("empty encryption key")
		}

		if strings.Contains(
			output,
			entry.Key,
		) {
			t.Fatal("CLI exposed encryption key material")
		}
	}
}
