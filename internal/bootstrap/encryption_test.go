package bootstrap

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

func TestNewSecretEncryption(t *testing.T) {
	ctx := context.Background()

	keyringPath := filepath.Join(
		t.TempDir(),
		"keyring.json",
	)

	if err := encryption.CreateKeyring(
		keyringPath,
		"bootstrap-test",
	); err != nil {
		t.Fatal(err)
	}

	t.Run("local provider initialization", func(t *testing.T) {
		service, cleanup, err := newSecretEncryption(
			ctx,
			config.SecretsConfig{
				Provider:    "local",
				KeyringFile: keyringPath,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()

		binding := encryption.Binding{
			WorkspaceID: uuid.New(),
			SecretID:    uuid.New(),
			VersionID:   uuid.New(),
		}

		value := []byte("bootstrap encryption test")

		envelope, err := service.Seal(
			ctx,
			binding,
			value,
		)
		if err != nil {
			t.Fatal(err)
		}

		if envelope.WrappedKey.Ref.Provider != encryption.ProviderLocal {
			t.Fatal("unexpected encryption provider")
		}

		if envelope.WrappedKey.Ref.KeyID != "bootstrap-test" {
			t.Fatal("unexpected wrapping key identity")
		}

		got, err := service.Open(
			ctx,
			binding,
			envelope,
		)

		if err != nil ||
			!bytes.Equal(got, value) {
			t.Fatal("secret round trip failed", err)
		}

		clear(got)
	})

	t.Run("missing keyring fails closed", func(t *testing.T) {
		service, cleanup, err := newSecretEncryption(
			ctx,
			config.SecretsConfig{
				Provider: "local",

				KeyringFile: filepath.Join(
					t.TempDir(),
					"missing-keyring.json",
				),
			},
		)

		if !errors.Is(
			err,
			encryption.ErrInvalidConfiguration,
		) {
			t.Fatal("missing keyring accepted")
		}

		if service != nil || cleanup != nil {
			t.Fatal("invalid encryption service returned")
		}
	})

	t.Run("OpenBao does not fall back to local", func(t *testing.T) {
		service, cleanup, err := newSecretEncryption(
			ctx,
			config.SecretsConfig{
				Provider:    "openbao",
				KeyringFile: keyringPath,
			},
		)

		if err == nil {
			t.Fatal("invalid OpenBao configuration accepted")
		}

		if service != nil || cleanup != nil {
			t.Fatal("unexpected local provider fallback")
		}
	})

	t.Run("insecure OpenBao endpoint rejected", func(t *testing.T) {
		service, cleanup, err := newSecretEncryption(
			ctx,
			config.SecretsConfig{
				Provider: "openbao",

				OpenBao: config.OpenBaoConfig{
					Address:    "http://127.0.0.1:8200",
					InstanceID: "test",
					Mount:      "transit",
					KeyName:    "swellfin",

					TokenFile: filepath.Join(
						t.TempDir(),
						"token",
					),
				},
			},
		)

		if !errors.Is(
			err,
			encryption.ErrInvalidConfiguration,
		) {
			t.Fatal("insecure OpenBao endpoint accepted")
		}

		if service != nil || cleanup != nil {
			t.Fatal("invalid encryption service returned")
		}
	})

	t.Run("unsupported provider rejected", func(t *testing.T) {
		service, cleanup, err := newSecretEncryption(
			ctx,
			config.SecretsConfig{
				Provider: "vault",
			},
		)

		if err == nil ||
			service != nil ||
			cleanup != nil {
			t.Fatal("unsupported provider accepted")
		}
	})

	t.Run("cancelled initialization", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()

		service, cleanup, err := newSecretEncryption(
			cancelled,
			config.SecretsConfig{
				Provider:    "local",
				KeyringFile: keyringPath,
			},
		)

		if !errors.Is(err, context.Canceled) ||
			service != nil ||
			cleanup != nil {
			t.Fatal("cancellation ignored")
		}
	})
}
