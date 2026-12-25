package encryption

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func testKeyEntry(
	t *testing.T,
	version uint32,
) KeyringEntry {
	t.Helper()

	raw := make([]byte, KeyBytes)
	defer clear(raw)

	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}

	return KeyringEntry{
		Version: version,
		Key:     base64.StdEncoding.EncodeToString(raw),
	}
}

func testLocal(
	t *testing.T,
	id string,
	active uint32,
	entries ...KeyringEntry,
) *LocalProvider {
	t.Helper()

	data, err := json.Marshal(Keyring{
		FormatVersion: 1,
		KeyID:         id,
		ActiveVersion: active,
		Keys:          entries,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)

	provider, err := ParseLocalProvider(data)
	if err != nil {
		t.Fatal(err)
	}

	return provider
}

func testBinding() Binding {
	return Binding{
		WorkspaceID:   uuid.New(),
		EnvironmentID: uuid.New(),
		SecretID:      uuid.New(),
		VersionID:     uuid.New(),
	}
}

func testService(
	t *testing.T,
	provider KeyProvider,
	readers ...KeyProvider,
) *Service {
	t.Helper()

	service, err := NewService(
		provider,
		readers...,
	)
	if err != nil {
		t.Fatal(err)
	}

	return service
}

func TestEnvelopeRoundTripAndIsolation(t *testing.T) {
	ctx := context.Background()

	provider := testLocal(
		t,
		"test-key",
		1,
		testKeyEntry(t, 1),
	)

	service := testService(t, provider)
	binding := testBinding()

	value := []byte{0, 1, 2, 255, 10, 0}

	first, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	second, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(first.Ciphertext, second.Ciphertext) ||
		bytes.Equal(
			first.WrappedKey.Ciphertext,
			second.WrappedKey.Ciphertext,
		) {
		t.Fatal("encryption did not randomize ciphertext")
	}

	opened, err := service.Open(
		ctx,
		binding,
		first,
	)
	if err != nil || !bytes.Equal(opened, value) {
		t.Fatal("round trip failed", err)
	}

	clear(opened)

	tests := map[string]func(*Binding){
		"workspace": func(b *Binding) {
			b.WorkspaceID = uuid.New()
		},
		"environment": func(b *Binding) {
			b.EnvironmentID = uuid.New()
		},
		"scope": func(b *Binding) {
			b.EnvironmentID = uuid.Nil
		},
		"secret": func(b *Binding) {
			b.SecretID = uuid.New()
		},
		"version": func(b *Binding) {
			b.VersionID = uuid.New()
		},
	}

	for name, modify := range tests {
		t.Run(name, func(t *testing.T) {
			other := binding
			modify(&other)

			got, err := service.Open(
				ctx,
				other,
				first,
			)
			if err == nil || got != nil {
				t.Fatal("cross-context decryption succeeded")
			}
		})
	}

	t.Run("bad value ciphertext", func(t *testing.T) {
		tampered := first

		tampered.Ciphertext = bytes.Clone(
			first.Ciphertext,
		)

		tampered.Ciphertext[len(tampered.Ciphertext)-1] ^= 1

		got, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrDecryption) ||
			got != nil {
			t.Fatal("tampered ciphertext accepted")
		}
	})

	t.Run("bad wrapped key", func(t *testing.T) {
		tampered := first

		tampered.WrappedKey.Ciphertext = bytes.Clone(
			first.WrappedKey.Ciphertext,
		)

		tampered.WrappedKey.Ciphertext[0] ^= 1

		got, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrDecryption) ||
			got != nil {
			t.Fatal("tampered wrapped key accepted")
		}
	})

	t.Run("unknown format", func(t *testing.T) {
		tampered := first
		tampered.FormatVersion++

		_, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrInvalidEnvelope) {
			t.Fatal("unknown format accepted")
		}
	})

	t.Run("unknown algorithm", func(t *testing.T) {
		tampered := first
		tampered.Algorithm = "unknown"

		_, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrInvalidEnvelope) {
			t.Fatal("unknown algorithm accepted")
		}
	})

	t.Run("unknown provider", func(t *testing.T) {
		tampered := first
		tampered.WrappedKey.Ref.Provider = "unknown"

		_, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrKeyUnavailable) {
			t.Fatal("unknown provider accepted")
		}
	})

	t.Run("unknown wrapping version", func(t *testing.T) {
		tampered := first
		tampered.WrappedKey.Version++

		_, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrKeyUnavailable) {
			t.Fatal("unknown wrapping key accepted")
		}
	})

	t.Run("swap wrapped data key", func(t *testing.T) {
		tampered := first
		tampered.WrappedKey = second.WrappedKey

		_, err := service.Open(
			ctx,
			binding,
			tampered,
		)

		if !errors.Is(err, ErrDecryption) {
			t.Fatal("mismatched data key accepted")
		}
	})

	t.Run("workspace scope and empty value", func(t *testing.T) {
		workspace := binding
		workspace.EnvironmentID = uuid.Nil

		empty, err := service.Seal(
			ctx,
			workspace,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}

		got, err := service.Open(
			ctx,
			workspace,
			empty,
		)

		if err != nil || len(got) != 0 {
			t.Fatal("empty value failed")
		}
	})

	t.Run("size and context", func(t *testing.T) {
		_, err := service.Seal(
			ctx,
			binding,
			make([]byte, MaxSecretBytes+1),
		)

		if !errors.Is(err, ErrInvalidValue) {
			t.Fatal("oversized value accepted")
		}

		_, err = service.Seal(
			ctx,
			Binding{},
			nil,
		)

		if !errors.Is(err, ErrInvalidContext) {
			t.Fatal("invalid context accepted")
		}

		cancelled, cancel := context.WithCancel(ctx)
		cancel()

		_, err = service.Seal(
			cancelled,
			binding,
			nil,
		)

		if !errors.Is(err, context.Canceled) {
			t.Fatal("cancellation ignored")
		}
	})
}

func TestEnvelopeKeyRotation(t *testing.T) {
	ctx := context.Background()
	binding := testBinding()

	oldKey := testKeyEntry(t, 1)
	newKey := testKeyEntry(t, 2)

	old := testService(
		t,
		testLocal(t, "test-key", 1, oldKey),
	)

	value := []byte("rotation test")

	envelope, err := old.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	rotated := testService(
		t,
		testLocal(
			t,
			"test-key",
			2,
			oldKey,
			newKey,
		),
	)

	replaced, err := rotated.Rewrap(
		ctx,
		binding,
		envelope,
	)
	if err != nil {
		t.Fatal(err)
	}

	if replaced.WrappedKey.Version != 2 ||
		!bytes.Equal(
			replaced.Ciphertext,
			envelope.Ciphertext,
		) ||
		bytes.Equal(
			replaced.WrappedKey.Ciphertext,
			envelope.WrappedKey.Ciphertext,
		) {
		t.Fatal("rewrap did not preserve encrypted value")
	}

	retired := testService(
		t,
		testLocal(t, "test-key", 2, newKey),
	)

	for _, service := range []*Service{
		rotated,
		retired,
	} {
		got, err := service.Open(
			ctx,
			binding,
			replaced,
		)

		if err != nil ||
			!bytes.Equal(got, value) {
			t.Fatal("rotated record not decryptable", err)
		}

		clear(got)
	}

	_, err = retired.Open(
		ctx,
		binding,
		envelope,
	)

	if !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("retired key unexpectedly available")
	}

	other := testLocal(
		t,
		"other-key",
		1,
		testKeyEntry(t, 1),
	)

	migrator := testService(
		t,
		other,
		testLocal(t, "test-key", 2, newKey),
	)

	migrated, err := migrator.Rewrap(
		ctx,
		binding,
		replaced,
	)
	if err != nil {
		t.Fatal(err)
	}

	got, err := testService(t, other).Open(
		ctx,
		binding,
		migrated,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("provider migration failed", err)
	}

	clear(got)
}

func TestLocalKeyringValidation(t *testing.T) {
	key := testKeyEntry(t, 1)

	tests := map[string]Keyring{
		"wrong format": {
			FormatVersion: 2,
			KeyID:         "test",
			ActiveVersion: 1,
			Keys:          []KeyringEntry{key},
		},
		"missing active": {
			FormatVersion: 1,
			KeyID:         "test",
			ActiveVersion: 2,
			Keys:          []KeyringEntry{key},
		},
		"invalid name": {
			FormatVersion: 1,
			KeyID:         "../test",
			ActiveVersion: 1,
			Keys:          []KeyringEntry{key},
		},
		"duplicate version": {
			FormatVersion: 1,
			KeyID:         "test",
			ActiveVersion: 1,
			Keys: []KeyringEntry{
				key,
				testKeyEntry(t, 1),
			},
		},
		"reused key": {
			FormatVersion: 1,
			KeyID:         "test",
			ActiveVersion: 1,
			Keys: []KeyringEntry{
				key,
				{
					Version: 2,
					Key:     key.Key,
				},
			},
		},
		"zero key": {
			FormatVersion: 1,
			KeyID:         "test",
			ActiveVersion: 1,
			Keys: []KeyringEntry{
				{
					Version: 1,
					Key: base64.StdEncoding.EncodeToString(
						make([]byte, KeyBytes),
					),
				},
			},
		},
	}

	for name, bad := range tests {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(bad)
			if err != nil {
				t.Fatal(err)
			}

			_, err = ParseLocalProvider(data)

			if !errors.Is(
				err,
				ErrInvalidConfiguration,
			) {
				t.Fatal("invalid keyring accepted")
			}
		})
	}

	data, err := json.Marshal(Keyring{
		FormatVersion: 1,
		KeyID:         "test",
		ActiveVersion: 1,
		Keys:          []KeyringEntry{key},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)

	path := filepath.Join(
		t.TempDir(),
		"keyring.json",
	)

	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadLocalProvider(path); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = LoadLocalProvider(path)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("insecure keyring permissions accepted")
	}

	_, err = ParseLocalProvider(
		append(
			bytes.Clone(data),
			[]byte("{}")...,
		),
	)

	if !errors.Is(err, ErrInvalidConfiguration) {
		t.Fatal("trailing data accepted")
	}
}
