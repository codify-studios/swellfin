package encryption

import (
	"bytes"
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"regexp"
)

const (
	ProviderLocal   = "local"
	keyringMaxBytes = 128 * 1024
	maxKeyVersions  = 128
)

var pathSegment = regexp.MustCompile(
	`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}$`,
)

type Keyring struct {
	FormatVersion int            `json:"formatVersion"`
	KeyID         string         `json:"keyId"`
	ActiveVersion uint32         `json:"activeVersion"`
	Keys          []KeyringEntry `json:"keys"`
}

type KeyringEntry struct {
	Version uint32 `json:"version"`
	Key     string `json:"key"`
}

type LocalProvider struct {
	ref    KeyRef
	active uint32
	keys   map[uint32][KeyBytes]byte
}

var _ KeyProvider = (*LocalProvider)(nil)

// LoadLocalProvider reads an operator-supplied private keyring file.
func LoadLocalProvider(
	path string,
) (*LocalProvider, error) {
	data, err := readPrivateFile(
		path,
		keyringMaxBytes,
	)
	if err != nil {
		return nil, err
	}
	defer clear(data)

	return ParseLocalProvider(data)
}

// ParseLocalProvider parses a bounded keyring.
//
// JSON decoding may allocate copies of key material.
// Go cannot guarantee complete memory erasure.
func ParseLocalProvider(
	data []byte,
) (*LocalProvider, error) {
	if len(data) == 0 ||
		len(data) > keyringMaxBytes {
		return nil, ErrInvalidConfiguration
	}

	decoder := json.NewDecoder(
		bytes.NewReader(data),
	)
	decoder.DisallowUnknownFields()

	var keyring Keyring

	if err := decoder.Decode(&keyring); err != nil {
		return nil, ErrInvalidConfiguration
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, ErrInvalidConfiguration
	}

	if keyring.FormatVersion != 1 ||
		!pathSegment.MatchString(keyring.KeyID) ||
		keyring.ActiveVersion == 0 ||
		len(keyring.Keys) == 0 ||
		len(keyring.Keys) > maxKeyVersions {
		return nil, ErrInvalidConfiguration
	}

	p := &LocalProvider{
		ref: KeyRef{
			Provider: ProviderLocal,
			KeyID:    keyring.KeyID,
		},
		active: keyring.ActiveVersion,
		keys:   make(map[uint32][KeyBytes]byte),
	}

	seen := make(map[[KeyBytes]byte]bool)

	for _, entry := range keyring.Keys {
		raw, err := base64.StdEncoding.
			Strict().
			DecodeString(entry.Key)

		if err != nil ||
			len(raw) != KeyBytes ||
			entry.Version == 0 {
			clear(raw)
			return nil, ErrInvalidConfiguration
		}

		var key [KeyBytes]byte

		copy(key[:], raw)
		clear(raw)

		_, exists := p.keys[entry.Version]

		if exists ||
			seen[key] ||
			key == ([KeyBytes]byte{}) {
			return nil, ErrInvalidConfiguration
		}

		seen[key] = true
		p.keys[entry.Version] = key

		clear(key[:])
	}

	if _, ok := p.keys[p.active]; !ok {
		return nil, ErrInvalidConfiguration
	}

	return p, nil
}

func (p *LocalProvider) Ref() KeyRef {
	return p.ref
}

func (p *LocalProvider) Wrap(
	ctx context.Context,
	dek []byte,
	binding []byte,
) (WrappedKey, error) {
	if err := ctx.Err(); err != nil {
		return WrappedKey{}, err
	}

	if len(dek) != KeyBytes ||
		len(binding) == 0 {
		return WrappedKey{}, ErrInvalidEnvelope
	}

	key, aad, err := p.derive(
		p.active,
		binding,
	)
	if err != nil {
		return WrappedKey{}, err
	}
	defer clear(key)

	aead, err := newAEAD(key)
	if err != nil {
		return WrappedKey{}, ErrEncryption
	}

	return WrappedKey{
		Ref:     p.ref,
		Version: p.active,
		Ciphertext: aead.Seal(
			nil,
			nil,
			dek,
			aad,
		),
	}, nil
}

func (p *LocalProvider) Unwrap(
	ctx context.Context,
	wrapped WrappedKey,
	binding []byte,
) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if wrapped.Ref != p.ref ||
		len(wrapped.Ciphertext) != KeyBytes+gcmOverhead ||
		len(binding) == 0 {
		return nil, ErrInvalidEnvelope
	}

	key, aad, err := p.derive(
		wrapped.Version,
		binding,
	)
	if err != nil {
		return nil, err
	}
	defer clear(key)

	aead, err := newAEAD(key)
	if err != nil {
		return nil, ErrDecryption
	}

	dek, err := aead.Open(
		nil,
		nil,
		wrapped.Ciphertext,
		aad,
	)
	if err != nil {
		return nil, ErrDecryption
	}

	return dek, nil
}

func (p *LocalProvider) Rewrap(
	ctx context.Context,
	wrapped WrappedKey,
	binding []byte,
) (WrappedKey, error) {
	dek, err := p.Unwrap(
		ctx,
		wrapped,
		binding,
	)
	defer clear(dek)

	if err != nil {
		return WrappedKey{}, err
	}

	if wrapped.Version == p.active {
		return wrapped, nil
	}

	return p.Wrap(
		ctx,
		dek,
		binding,
	)
}

// Derive a separate wrapping key per immutable resource version
// and keyring version.
func (p *LocalProvider) derive(
	version uint32,
	binding []byte,
) ([]byte, []byte, error) {
	master, ok := p.keys[version]
	if !ok {
		return nil, nil, ErrKeyUnavailable
	}
	defer clear(master[:])

	aad := []byte(
		"swellfin/local-wrap/hkdf-sha256/aes-256-gcm/v1\x00",
	)

	aad = append(aad, p.ref.KeyID...)
	aad = append(aad, 0)
	aad = binary.BigEndian.AppendUint32(aad, version)
	aad = append(aad, binding...)

	key, err := hkdf.Key(
		sha256.New,
		master[:],
		nil,
		string(aad),
		KeyBytes,
	)
	if err != nil {
		return nil, nil, ErrEncryption
	}

	return key, aad, nil
}

func readPrivateFile(
	path string,
	limit int64,
) ([]byte, error) {
	if path == "" {
		return nil, ErrInvalidConfiguration
	}

	info, err := os.Stat(path)
	if err != nil ||
		!info.Mode().IsRegular() ||
		info.Mode().Perm()&0o077 != 0 {
		return nil, ErrInvalidConfiguration
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, ErrInvalidConfiguration
	}
	defer file.Close()

	info, err = file.Stat()
	if err != nil ||
		!info.Mode().IsRegular() ||
		info.Mode().Perm()&0o077 != 0 ||
		info.Size() > limit {
		return nil, ErrInvalidConfiguration
	}

	data, err := io.ReadAll(
		io.LimitReader(file, limit+1),
	)

	if err != nil ||
		int64(len(data)) > limit ||
		len(data) == 0 {
		clear(data)
		return nil, ErrInvalidConfiguration
	}

	return data, nil
}
