package encryption

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
)

var (
	ErrKeyringExists = errors.New(
		"keyring destination already exists",
	)

	ErrKeyringWrite = errors.New(
		"could not write keyring",
	)

	ErrInvalidKeyringVersion = errors.New(
		"invalid keyring version",
	)
)

// CreateKeyring generates the initial local wrapping key.
//
// Existing files are never overwritten.
func CreateKeyring(
	path string,
	keyID string,
) error {
	if !pathSegment.MatchString(keyID) {
		return ErrInvalidConfiguration
	}

	entry, err := generateKeyringEntry(1)
	if err != nil {
		return err
	}

	keyring := Keyring{
		FormatVersion: 1,
		KeyID:         keyID,
		ActiveVersion: 1,
		Keys: []KeyringEntry{
			entry,
		},
	}

	return writeNewKeyring(
		path,
		keyring,
	)
}

// StageKeyringVersion generates a new key version without
// changing the currently active version.
//
// The source file remains unchanged.
func StageKeyringVersion(
	source string,
	destination string,
) (uint32, error) {
	keyring, err := readKeyringForChange(source)
	if err != nil {
		return 0, err
	}

	if len(keyring.Keys) >= maxKeyVersions {
		return 0, ErrInvalidKeyringVersion
	}

	var latest uint32

	for _, entry := range keyring.Keys {
		if entry.Version > latest {
			latest = entry.Version
		}
	}

	if latest == math.MaxUint32 {
		return 0, ErrInvalidKeyringVersion
	}

	version := latest + 1

	entry, err := generateKeyringEntry(version)
	if err != nil {
		return 0, err
	}

	keyring.Keys = append(
		keyring.Keys,
		entry,
	)

	if err := writeNewKeyring(
		destination,
		keyring,
	); err != nil {
		return 0, err
	}

	return version, nil
}

// ActivateKeyringVersion creates a new keyring with the
// selected newer version active.
//
// Previous key versions are retained for decryption.
func ActivateKeyringVersion(
	source string,
	destination string,
	version uint32,
) error {
	keyring, err := readKeyringForChange(source)
	if err != nil {
		return err
	}

	if version <= keyring.ActiveVersion {
		return ErrInvalidKeyringVersion
	}

	found := false

	for _, entry := range keyring.Keys {
		if entry.Version == version {
			found = true
			break
		}
	}

	if !found {
		return ErrInvalidKeyringVersion
	}

	keyring.ActiveVersion = version

	return writeNewKeyring(
		destination,
		keyring,
	)
}

func generateKeyringEntry(
	version uint32,
) (KeyringEntry, error) {
	if version == 0 {
		return KeyringEntry{}, ErrInvalidKeyringVersion
	}

	key := make([]byte, KeyBytes)
	defer clear(key)

	if _, err := rand.Read(key); err != nil {
		return KeyringEntry{}, ErrEncryption
	}

	return KeyringEntry{
		Version: version,
		Key: base64.StdEncoding.
			EncodeToString(key),
	}, nil
}

func readKeyringForChange(
	path string,
) (Keyring, error) {
	data, err := readPrivateFile(
		path,
		keyringMaxBytes,
	)
	if err != nil {
		return Keyring{}, err
	}
	defer clear(data)

	// Validate the existing file before making any changes.
	if _, err := ParseLocalProvider(data); err != nil {
		return Keyring{}, err
	}

	var keyring Keyring

	if err := json.Unmarshal(
		data,
		&keyring,
	); err != nil {
		return Keyring{}, ErrInvalidConfiguration
	}

	return keyring, nil
}

// writeNewKeyring publishes a complete private keyring file
// without replacing an existing destination.
//
// The parent directory must be controlled by the operator.
func writeNewKeyring(
	path string,
	keyring Keyring,
) error {
	if path == "" {
		return ErrInvalidConfiguration
	}

	data, err := json.MarshalIndent(
		keyring,
		"",
		"  ",
	)
	if err != nil {
		return ErrKeyringWrite
	}

	data = append(data, '\n')
	defer clear(data)

	if _, err := ParseLocalProvider(data); err != nil {
		return err
	}

	directory := filepath.Dir(path)

	info, err := os.Stat(directory)
	if err != nil ||
		!info.IsDir() ||
		info.Mode().Perm()&0o022 != 0 {
		return ErrInvalidConfiguration
	}

	temporary, err := os.CreateTemp(
		directory,
		".swellfin-keyring-*",
	)
	if err != nil {
		return ErrKeyringWrite
	}

	temporaryPath := temporary.Name()

	defer func() {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
	}()

	if err := temporary.Chmod(0o600); err != nil {
		return ErrKeyringWrite
	}

	if _, err := temporary.Write(data); err != nil {
		return ErrKeyringWrite
	}

	if err := temporary.Sync(); err != nil {
		return ErrKeyringWrite
	}

	if err := temporary.Close(); err != nil {
		return ErrKeyringWrite
	}

	// Link publishes the completed file without overwriting
	// an existing file or symlink at the destination.
	if err := os.Link(
		temporaryPath,
		path,
	); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrKeyringExists
		}

		return ErrKeyringWrite
	}

	if err := os.Remove(temporaryPath); err != nil {
		return ErrKeyringWrite
	}

	parent, err := os.Open(directory)
	if err != nil {
		return ErrKeyringWrite
	}
	defer parent.Close()

	if err := parent.Sync(); err != nil {
		return ErrKeyringWrite
	}

	return nil
}
