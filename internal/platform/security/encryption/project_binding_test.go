package encryption

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestLegacySecretBindingCompatibility(t *testing.T) {
	workspaceID := uuid.New()
	secretID := uuid.New()
	versionID := uuid.New()

	tests := []struct {
		name          string
		environmentID uuid.UUID
	}{
		{
			name: "workspace",
		},
		{
			name:          "environment",
			environmentID: uuid.New(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binding := Binding{
				WorkspaceID:   workspaceID,
				EnvironmentID: tt.environmentID,
				SecretID:      secretID,
				VersionID:     versionID,
			}

			expected := []byte(
				"swellfin/secret-envelope/aes-256-gcm/v1\x00",
			)

			expected = append(expected, workspaceID[:]...)
			expected = append(expected, tt.environmentID[:]...)
			expected = append(expected, secretID[:]...)
			expected = append(expected, versionID[:]...)

			actual, err := binding.bytes()
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(actual, expected) {
				t.Fatal("legacy encryption context changed")
			}
		})
	}
}

func TestProjectEnvelopeBinding(t *testing.T) {
	ctx := context.Background()

	provider := testLocal(
		t,
		"project-test-key",
		1,
		testKeyEntry(t, 1),
	)

	service := testService(t, provider)

	binding := Binding{
		WorkspaceID: uuid.New(),
		ProjectID:   uuid.New(),
		SecretID:    uuid.New(),
		VersionID:   uuid.New(),
	}

	value := []byte("project-secret-test")

	envelope, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	opened, err := service.Open(
		ctx,
		binding,
		envelope,
	)

	if err != nil || !bytes.Equal(opened, value) {
		t.Fatal("project secret round trip failed")
	}

	clear(opened)

	tests := []struct {
		name   string
		modify func(*Binding)
	}{
		{
			name: "foreign workspace",
			modify: func(b *Binding) {
				b.WorkspaceID = uuid.New()
			},
		},
		{
			name: "foreign project",
			modify: func(b *Binding) {
				b.ProjectID = uuid.New()
			},
		},
		{
			name: "workspace scope",
			modify: func(b *Binding) {
				b.ProjectID = uuid.Nil
			},
		},
		{
			name: "environment scope with identical resource ID",
			modify: func(b *Binding) {
				b.EnvironmentID = b.ProjectID
				b.ProjectID = uuid.Nil
			},
		},
		{
			name: "foreign secret",
			modify: func(b *Binding) {
				b.SecretID = uuid.New()
			},
		},
		{
			name: "foreign version",
			modify: func(b *Binding) {
				b.VersionID = uuid.New()
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			modified := binding
			tt.modify(&modified)

			opened, err := service.Open(
				ctx,
				modified,
				envelope,
			)
			defer clear(opened)

			if err == nil || opened != nil {
				t.Fatal("cross-context decryption succeeded")
			}

			_, err = service.Rewrap(
				ctx,
				modified,
				envelope,
			)

			if err == nil {
				t.Fatal("cross-context rewrap succeeded")
			}
		})
	}

	t.Run("ambiguous scope", func(t *testing.T) {
		invalid := binding
		invalid.EnvironmentID = uuid.New()

		_, err := service.Seal(
			ctx,
			invalid,
			value,
		)

		if !errors.Is(err, ErrInvalidContext) {
			t.Fatal("ambiguous scope accepted")
		}

		_, err = service.Open(
			ctx,
			invalid,
			envelope,
		)

		if !errors.Is(err, ErrInvalidContext) {
			t.Fatal("ambiguous scope accepted during decryption")
		}
	})
}

func TestProjectEnvelopeKeyRotation(t *testing.T) {
	ctx := context.Background()

	oldKey := testKeyEntry(t, 1)
	newKey := testKeyEntry(t, 2)

	binding := Binding{
		WorkspaceID: uuid.New(),
		ProjectID:   uuid.New(),
		SecretID:    uuid.New(),
		VersionID:   uuid.New(),
	}

	originalService := testService(
		t,
		testLocal(
			t,
			"project-rotation",
			1,
			oldKey,
		),
	)

	value := []byte("project-rotation-test")

	original, err := originalService.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	rotatedService := testService(
		t,
		testLocal(
			t,
			"project-rotation",
			2,
			oldKey,
			newKey,
		),
	)

	rewrapped, err := rotatedService.Rewrap(
		ctx,
		binding,
		original,
	)
	if err != nil {
		t.Fatal(err)
	}

	if rewrapped.WrappedKey.Version != 2 {
		t.Fatal("project secret wrapping version was not updated")
	}

	if !bytes.Equal(
		original.Ciphertext,
		rewrapped.Ciphertext,
	) {
		t.Fatal("project secret ciphertext changed during rewrap")
	}

	newOnlyService := testService(
		t,
		testLocal(
			t,
			"project-rotation",
			2,
			newKey,
		),
	)

	opened, err := newOnlyService.Open(
		ctx,
		binding,
		rewrapped,
	)
	defer clear(opened)

	if err != nil || !bytes.Equal(opened, value) {
		t.Fatal("rewrapped project secret is not decryptable")
	}

	_, err = newOnlyService.Open(
		ctx,
		binding,
		original,
	)

	if !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal("historical wrapping key unexpectedly available")
	}
}
