package encryption

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestKeyringLifecycle(t *testing.T) {
	ctx := context.Background()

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

	t.Log("creating initial keyring")

	if err := CreateKeyring(
		initialPath,
		"swellfin",
	); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(initialPath)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Fatal("keyring permissions are not private")
	}

	original, err := os.ReadFile(initialPath)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(original)

	t.Log("preventing accidental keyring overwrite")

	err = CreateKeyring(
		initialPath,
		"swellfin",
	)

	if !errors.Is(err, ErrKeyringExists) {
		t.Fatal("existing keyring was not protected")
	}

	initial, err := LoadLocalProvider(initialPath)
	if err != nil {
		t.Fatal(err)
	}

	if initial.active != 1 ||
		len(initial.keys) != 1 {
		t.Fatal("invalid initial keyring")
	}

	service := testService(
		t,
		initial,
	)

	binding := testBinding()
	value := []byte("keyring lifecycle test")

	envelope, err := service.Seal(
		ctx,
		binding,
		value,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("staging a new wrapping key version")

	version, err := StageKeyringVersion(
		initialPath,
		stagedPath,
	)
	if err != nil {
		t.Fatal(err)
	}

	if version != 2 {
		t.Fatal("unexpected staged key version")
	}

	staged, err := LoadLocalProvider(stagedPath)
	if err != nil {
		t.Fatal(err)
	}

	if staged.active != 1 {
		t.Fatal("staging changed the active key")
	}

	if len(staged.keys) != 2 {
		t.Fatal("staged keyring is missing a key")
	}

	if initial.keys[1] != staged.keys[1] {
		t.Fatal("staging changed historical key material")
	}

	if staged.keys[1] == staged.keys[2] {
		t.Fatal("staging reused existing key material")
	}

	t.Log("verifying the original file was not changed")

	current, err := os.ReadFile(initialPath)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(current)

	if !bytes.Equal(original, current) {
		t.Fatal("original keyring was modified")
	}

	t.Log("ensuring staging still encrypts with version one")

	stagedService := testService(
		t,
		staged,
	)

	stagedEnvelope, err := stagedService.Seal(
		ctx,
		testBinding(),
		[]byte("staged key test"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if stagedEnvelope.WrappedKey.Version != 1 {
		t.Fatal("inactive key version used for encryption")
	}

	t.Log("activating the new key version")

	if err := ActivateKeyringVersion(
		stagedPath,
		activePath,
		2,
	); err != nil {
		t.Fatal(err)
	}

	active, err := LoadLocalProvider(activePath)
	if err != nil {
		t.Fatal(err)
	}

	if active.active != 2 ||
		len(active.keys) != 2 {
		t.Fatal("invalid activated keyring")
	}

	if active.keys[1] != initial.keys[1] {
		t.Fatal("activation changed historical key")
	}

	activeService := testService(
		t,
		active,
	)

	t.Log("decrypting data encrypted before activation")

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

	t.Log("rewrapping data with the active key")

	updated, err := activeService.Rewrap(
		ctx,
		binding,
		envelope,
	)
	if err != nil {
		t.Fatal(err)
	}

	if updated.WrappedKey.Version != 2 {
		t.Fatal("rewrap did not use active key")
	}

	if !bytes.Equal(
		updated.Ciphertext,
		envelope.Ciphertext,
	) {
		t.Fatal("rewrap modified encrypted secret value")
	}

	got, err = activeService.Open(
		ctx,
		binding,
		updated,
	)

	if err != nil ||
		!bytes.Equal(got, value) {
		t.Fatal("rewrapped secret cannot be opened", err)
	}

	clear(got)

	t.Log("rejecting activation of unknown key version")

	err = ActivateKeyringVersion(
		activePath,
		filepath.Join(directory, "unknown.json"),
		3,
	)

	if !errors.Is(err, ErrInvalidKeyringVersion) {
		t.Fatal("unknown version was accepted")
	}

	t.Log("rejecting accidental key version downgrade")

	err = ActivateKeyringVersion(
		activePath,
		filepath.Join(directory, "downgrade.json"),
		1,
	)

	if !errors.Is(err, ErrInvalidKeyringVersion) {
		t.Fatal("key version downgrade was accepted")
	}

	t.Log("preventing in-place staging")

	_, err = StageKeyringVersion(
		activePath,
		activePath,
	)

	if !errors.Is(err, ErrKeyringExists) {
		t.Fatal("in-place keyring replacement accepted")
	}
}

func TestKeyringRejectsInvalidConfiguration(t *testing.T) {
	directory := t.TempDir()

	t.Run("invalid keyring identifier", func(t *testing.T) {
		err := CreateKeyring(
			filepath.Join(directory, "invalid.json"),
			"../invalid",
		)

		if !errors.Is(err, ErrInvalidConfiguration) {
			t.Fatal("invalid key identifier accepted")
		}
	})

	t.Run("missing source", func(t *testing.T) {
		_, err := StageKeyringVersion(
			filepath.Join(directory, "missing.json"),
			filepath.Join(directory, "staged.json"),
		)

		if !errors.Is(err, ErrInvalidConfiguration) {
			t.Fatal("missing source accepted")
		}
	})

	t.Run("corrupted keyring", func(t *testing.T) {
		path := filepath.Join(
			directory,
			"corrupted.json",
		)

		if err := os.WriteFile(
			path,
			[]byte(`{"formatVersion":1}`),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		_, err := StageKeyringVersion(
			path,
			filepath.Join(directory, "corrupted-staged.json"),
		)

		if !errors.Is(err, ErrInvalidConfiguration) {
			t.Fatal("corrupted keyring accepted")
		}
	})

	t.Run("destination symlink", func(t *testing.T) {
		target := filepath.Join(
			directory,
			"target.json",
		)

		link := filepath.Join(
			directory,
			"link.json",
		)

		sentinel := []byte("must not change")

		if err := os.WriteFile(
			target,
			sentinel,
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(
			target,
			link,
		); err != nil {
			t.Fatal(err)
		}

		err := CreateKeyring(
			link,
			"swellfin",
		)

		if !errors.Is(err, ErrKeyringExists) {
			t.Fatal("destination symlink accepted")
		}

		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(got, sentinel) {
			t.Fatal("symlink target was modified")
		}
	})

	t.Run("writable parent directory", func(t *testing.T) {
		path := filepath.Join(
			directory,
			"insecure",
		)

		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.Chmod(path, 0o777); err != nil {
			t.Fatal(err)
		}

		err := CreateKeyring(
			filepath.Join(path, "keyring.json"),
			"swellfin",
		)

		if !errors.Is(err, ErrInvalidConfiguration) {
			t.Fatal("insecure directory accepted")
		}
	})
}
