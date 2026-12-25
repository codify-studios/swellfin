// Package encryption protects recoverable secrets.
// It does not authorize callers.
package encryption

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"

	"github.com/google/uuid"
)

const (
	FormatVersion      = 1
	Algorithm          = "aes-256-gcm"
	KeyBytes           = 32
	MaxSecretBytes     = 64 * 1024
	maxWrappedKeyBytes = 16 * 1024
	gcmOverhead        = 28
)

var (
	ErrInvalidConfiguration = errors.New("invalid encryption configuration")
	ErrInvalidContext       = errors.New("invalid secret encryption context")
	ErrInvalidEnvelope      = errors.New("invalid secret envelope")
	ErrInvalidValue         = errors.New("invalid secret value")
	ErrKeyUnavailable       = errors.New("encryption key unavailable")
	ErrEncryption           = errors.New("secret encryption failed")
	ErrDecryption           = errors.New("secret decryption failed")
	ErrProviderUnavailable  = errors.New("key provider unavailable")
)

// Binding is reconstructed from authorized, authoritative resource
// identifiers, never from an untrusted encrypted payload.
//
// ProjectID identifies a directly project-scoped secret.
// EnvironmentID identifies an environment-scoped secret.
// Both are nil for workspace secrets.
//
// ProjectID and EnvironmentID must not both be set.
type Binding struct {
	WorkspaceID   uuid.UUID
	ProjectID     uuid.UUID
	EnvironmentID uuid.UUID
	SecretID      uuid.UUID
	VersionID     uuid.UUID
}

func (b Binding) bytes() ([]byte, error) {
	if b.WorkspaceID == uuid.Nil ||
		b.SecretID == uuid.Nil ||
		b.VersionID == uuid.Nil {
		return nil, ErrInvalidContext
	}

	if b.ProjectID != uuid.Nil &&
		b.EnvironmentID != uuid.Nil {
		return nil, ErrInvalidContext
	}

	if b.ProjectID != uuid.Nil {
		// Project scope has a distinct domain, preventing
		// confusion with environment and workspace scopes.
		data := []byte(
			"swellfin/secret-envelope/aes-256-gcm/project/v1\x00",
		)

		data = append(data, b.WorkspaceID[:]...)
		data = append(data, b.ProjectID[:]...)
		data = append(data, b.SecretID[:]...)
		data = append(data, b.VersionID[:]...)

		return data, nil
	}

	// Preserve the original context encoding for existing
	// workspace and environment secret versions.
	data := []byte(
		"swellfin/secret-envelope/aes-256-gcm/v1\x00",
	)

	data = append(data, b.WorkspaceID[:]...)
	data = append(data, b.EnvironmentID[:]...)
	data = append(data, b.SecretID[:]...)
	data = append(data, b.VersionID[:]...)

	return data, nil
}

// KeyRef identifies a configured provider and logical wrapping key.
// It never contains credentials or actual key material.
type KeyRef struct {
	Provider string
	KeyID    string
}

type WrappedKey struct {
	Ref        KeyRef
	Version    uint32
	Ciphertext []byte
}

// Envelope is the persistable encrypted value.
// Never serialize it into public RPC responses.
type Envelope struct {
	FormatVersion int
	Algorithm     string
	Ciphertext    []byte
	WrappedKey    WrappedKey
}

// KeyProvider wraps only a data encryption key, not the secret value.
type KeyProvider interface {
	Ref() KeyRef

	Wrap(
		context.Context,
		[]byte,
		[]byte,
	) (WrappedKey, error)

	Unwrap(
		context.Context,
		WrappedKey,
		[]byte,
	) ([]byte, error)

	Rewrap(
		context.Context,
		WrappedKey,
		[]byte,
	) (WrappedKey, error)
}

type Service struct {
	active    KeyProvider
	providers map[KeyRef]KeyProvider
}

// NewService selects one writer and optionally explicitly configured
// previous providers for migration and recovery.
func NewService(
	active KeyProvider,
	readers ...KeyProvider,
) (*Service, error) {
	if active == nil || !validRef(active.Ref()) {
		return nil, ErrInvalidConfiguration
	}

	s := &Service{
		active: active,
		providers: map[KeyRef]KeyProvider{
			active.Ref(): active,
		},
	}

	for _, reader := range readers {
		if reader == nil || !validRef(reader.Ref()) {
			return nil, ErrInvalidConfiguration
		}

		if _, exists := s.providers[reader.Ref()]; exists {
			return nil, ErrInvalidConfiguration
		}

		s.providers[reader.Ref()] = reader
	}

	return s, nil
}

func validRef(ref KeyRef) bool {
	return ref.Provider != "" &&
		len(ref.Provider) <= 64 &&
		ref.KeyID != "" &&
		len(ref.KeyID) <= 512
}

func validWrappedKey(key WrappedKey) bool {
	return validRef(key.Ref) &&
		key.Version != 0 &&
		len(key.Ciphertext) > 0 &&
		len(key.Ciphertext) <= maxWrappedKeyBytes
}

func validEnvelope(e Envelope) bool {
	return e.FormatVersion == FormatVersion &&
		e.Algorithm == Algorithm &&
		len(e.Ciphertext) >= gcmOverhead &&
		len(e.Ciphertext) <= MaxSecretBytes+gcmOverhead &&
		validWrappedKey(e.WrappedKey)
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != KeyBytes {
		return nil, ErrInvalidConfiguration
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrEncryption
	}

	return cipher.NewGCMWithRandomNonce(block)
}

func (s *Service) Seal(
	ctx context.Context,
	binding Binding,
	value []byte,
) (Envelope, error) {
	if err := ctx.Err(); err != nil {
		return Envelope{}, err
	}

	aad, err := binding.bytes()
	if err != nil {
		return Envelope{}, err
	}

	if len(value) > MaxSecretBytes {
		return Envelope{}, ErrInvalidValue
	}

	dek := make([]byte, KeyBytes)
	defer clear(dek)

	if _, err := rand.Read(dek); err != nil {
		return Envelope{}, ErrEncryption
	}

	aead, err := newAEAD(dek)
	if err != nil {
		return Envelope{}, err
	}

	ciphertext := aead.Seal(
		nil,
		nil,
		value,
		aad,
	)

	wrapped, err := s.active.Wrap(
		ctx,
		dek,
		aad,
	)
	if err != nil {
		return Envelope{}, err
	}

	if !validWrappedKey(wrapped) ||
		wrapped.Ref != s.active.Ref() {
		return Envelope{}, ErrInvalidEnvelope
	}

	return Envelope{
		FormatVersion: FormatVersion,
		Algorithm:     Algorithm,
		Ciphertext:    ciphertext,
		WrappedKey:    wrapped,
	}, nil
}

// Open is internal-only. The caller must enforce authorization,
// lifecycle and exact secret version before calling it.
func (s *Service) Open(
	ctx context.Context,
	binding Binding,
	envelope Envelope,
) ([]byte, error) {
	aad, provider, err := s.resolve(
		ctx,
		binding,
		envelope,
	)
	if err != nil {
		return nil, err
	}

	dek, err := provider.Unwrap(
		ctx,
		envelope.WrappedKey,
		aad,
	)
	defer clear(dek)

	if err != nil {
		return nil, err
	}

	aead, err := newAEAD(dek)
	if err != nil {
		return nil, ErrDecryption
	}

	value, err := aead.Open(
		nil,
		nil,
		envelope.Ciphertext,
		aad,
	)
	if err != nil {
		return nil, ErrDecryption
	}

	return value, nil
}

// Rewrap changes the wrapping key without decrypting the secret value.
//
// Cross-provider migration unwraps only the data encryption key and
// wraps it with the configured destination provider.
func (s *Service) Rewrap(
	ctx context.Context,
	binding Binding,
	envelope Envelope,
) (Envelope, error) {
	aad, provider, err := s.resolve(
		ctx,
		binding,
		envelope,
	)
	if err != nil {
		return Envelope{}, err
	}

	var wrapped WrappedKey

	if provider.Ref() == s.active.Ref() {
		wrapped, err = s.active.Rewrap(
			ctx,
			envelope.WrappedKey,
			aad,
		)
	} else {
		var dek []byte

		dek, err = provider.Unwrap(
			ctx,
			envelope.WrappedKey,
			aad,
		)
		defer clear(dek)

		if err == nil {
			if len(dek) != KeyBytes {
				return Envelope{}, ErrDecryption
			}

			wrapped, err = s.active.Wrap(
				ctx,
				dek,
				aad,
			)
		}
	}

	if err != nil {
		return Envelope{}, err
	}

	if !validWrappedKey(wrapped) ||
		wrapped.Ref != s.active.Ref() {
		return Envelope{}, ErrInvalidEnvelope
	}

	envelope.WrappedKey = wrapped

	return envelope, nil
}

func (s *Service) resolve(
	ctx context.Context,
	binding Binding,
	envelope Envelope,
) ([]byte, KeyProvider, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	aad, err := binding.bytes()
	if err != nil {
		return nil, nil, err
	}

	if !validEnvelope(envelope) {
		return nil, nil, ErrInvalidEnvelope
	}

	provider, ok := s.providers[envelope.WrappedKey.Ref]
	if !ok {
		return nil, nil, ErrKeyUnavailable
	}

	return aad, provider, nil
}
