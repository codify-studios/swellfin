package keyproviders

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestOpenActiveAndHistoricalReader(t *testing.T) {
	ctx := context.Background()

	directory := t.TempDir()

	oldPath := filepath.Join(
		directory,
		"previous.json",
	)

	activePath := filepath.Join(
		directory,
		"active.json",
	)

	if err := encryption.CreateKeyring(
		oldPath,
		"previous-keyring",
	); err != nil {
		t.Fatal(err)
	}

	if err := encryption.CreateKeyring(
		activePath,
		"active-keyring",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("encrypting historical secret with previous provider")

	oldService, closeOld, err := Open(
		ctx,
		config.SecretsConfig{
			Provider:    encryption.ProviderLocal,
			KeyringFile: oldPath,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	defer closeOld()

	binding := encryption.Binding{
		WorkspaceID: uuid.New(),
		SecretID:    uuid.New(),
		VersionID:   uuid.New(),
	}

	value := []byte("historical-provider-test-value")
	defer clear(value)

	oldEnvelope, err := oldService.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("initializing active writer and historical reader")

	cfg := config.SecretsConfig{
		Provider:    encryption.ProviderLocal,
		KeyringFile: activePath,
		Reader: &config.SecretProviderConfig{
			Provider:    encryption.ProviderLocal,
			KeyringFile: oldPath,
		},
	}

	service, cleanup, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}

	defer cleanup()

	opened, err := service.Open(
		ctx,
		binding,
		oldEnvelope,
	)

	if err != nil || !bytes.Equal(opened, value) {
		clear(opened)

		t.Fatal("historical reader could not decrypt secret")
	}

	clear(opened)

	t.Log("verifying new encryption uses only the active writer")

	newEnvelope, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	if newEnvelope.WrappedKey.Ref.KeyID != "active-keyring" {
		t.Fatal("new secret used incorrect encryption provider")
	}

	t.Log("rewrapping historical envelope")

	rewrapped, err := service.Rewrap(
		ctx,
		binding,
		oldEnvelope,
	)
	if err != nil {
		t.Fatal(err)
	}

	if rewrapped.WrappedKey.Ref.KeyID != "active-keyring" ||
		!bytes.Equal(
			rewrapped.Ciphertext,
			oldEnvelope.Ciphertext,
		) {
		t.Fatal("provider migration changed immutable value data")
	}

	t.Log("verifying historical reader can be removed after migration")

	cfg.Reader = nil

	activeOnly, closeActiveOnly, err := Open(
		ctx,
		cfg,
	)
	if err != nil {
		t.Fatal(err)
	}

	defer closeActiveOnly()

	opened, err = activeOnly.Open(
		ctx,
		binding,
		oldEnvelope,
	)

	if !errors.Is(err, encryption.ErrKeyUnavailable) ||
		opened != nil {
		clear(opened)

		t.Fatal("unconfigured historical key was accepted")
	}

	opened, err = activeOnly.Open(
		ctx,
		binding,
		rewrapped,
	)

	if err != nil || !bytes.Equal(opened, value) {
		clear(opened)

		t.Fatal("migrated value cannot be decrypted")
	}

	clear(opened)
}

func TestOpenRejectsDuplicateProviderIdentity(t *testing.T) {
	path := filepath.Join(
		t.TempDir(),
		"keyring.json",
	)

	if err := encryption.CreateKeyring(
		path,
		"duplicate-keyring",
	); err != nil {
		t.Fatal(err)
	}

	service, cleanup, err := Open(
		context.Background(),
		config.SecretsConfig{
			Provider:    encryption.ProviderLocal,
			KeyringFile: path,
			Reader: &config.SecretProviderConfig{
				Provider:    encryption.ProviderLocal,
				KeyringFile: path,
			},
		},
	)

	if cleanup != nil {
		defer cleanup()
	}

	if !errors.Is(
		err,
		encryption.ErrInvalidConfiguration,
	) || service != nil {
		t.Fatal("duplicate provider identity was accepted")
	}
}

func TestOpenRejectsUnavailableReader(t *testing.T) {
	directory := t.TempDir()

	activePath := filepath.Join(
		directory,
		"active.json",
	)

	missingPath := filepath.Join(
		directory,
		"missing-reader.json",
	)

	if err := encryption.CreateKeyring(
		activePath,
		"active-keyring",
	); err != nil {
		t.Fatal(err)
	}

	service, cleanup, err := Open(
		context.Background(),
		config.SecretsConfig{
			Provider:    encryption.ProviderLocal,
			KeyringFile: activePath,
			Reader: &config.SecretProviderConfig{
				Provider:    encryption.ProviderLocal,
				KeyringFile: missingPath,
			},
		},
	)

	if cleanup != nil {
		defer cleanup()
	}

	if err == nil || service != nil {
		t.Fatal("unavailable historical reader was ignored")
	}
}

func TestOpenCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	service, cleanup, err := Open(
		ctx,
		config.SecretsConfig{},
	)

	if cleanup != nil {
		defer cleanup()
	}

	if !errors.Is(err, context.Canceled) ||
		service != nil {
		t.Fatal("canceled initialization was accepted")
	}
}
