package agentpki

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func privateTestDirectory(t *testing.T) string {
	t.Helper()

	directory := t.TempDir()

	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	return directory
}

func TestAuthorityFileLifecycle(t *testing.T) {
	directory := privateTestDirectory(t)

	path := filepath.Join(
		directory,
		"agent-ca.pem",
	)

	t.Log("initializing persistent certificate authority")

	authority, err := InitAuthorityFile(path)
	if err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Fatalf(
			"unexpected file permissions: %o",
			info.Mode().Perm(),
		)
	}

	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(original)

	t.Log("loading existing certificate authority")

	loaded, err := LoadAuthorityFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(
		authority.CertificateDER(),
		loaded.CertificateDER(),
	) {
		t.Fatal("loaded authority certificate changed")
	}

	t.Log("issuing a certificate after reloading the CA")

	privateKey, csr, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	issued, err := loaded.Issue(
		csr,
		testCertificateIdentity(),
		time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(issued.CertificateDER) == 0 {
		t.Fatal("expected issued certificate")
	}

	t.Log("preventing accidental CA replacement")

	if _, err := InitAuthorityFile(path); !errors.Is(
		err,
		ErrAuthorityFileExists,
	) {
		t.Fatalf(
			"expected existing file error, got %v",
			err,
		)
	}

	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(current)

	if !bytes.Equal(original, current) {
		t.Fatal("existing CA file was modified")
	}

	t.Log("verifying cleanup of temporary files")

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 ||
		entries[0].Name() != "agent-ca.pem" {
		t.Fatal("unexpected temporary authority files")
	}

	t.Log("loading a read-only authority")

	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadAuthorityFile(path); err != nil {
		t.Fatal(err)
	}

	t.Log("rejecting unsafe authority permissions")

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadAuthorityFile(path); !errors.Is(
		err,
		ErrAuthorityFile,
	) {
		t.Fatal("unsafe authority file was accepted")
	}
}

func TestAuthorityFileValidation(t *testing.T) {
	directory := privateTestDirectory(t)

	t.Run("relative path", func(t *testing.T) {
		if _, err := InitAuthorityFile(
			"agent-ca.pem",
		); !errors.Is(err, ErrAuthorityFile) {
			t.Fatal("relative file path was accepted")
		}
	})

	t.Run("missing authority file", func(t *testing.T) {
		path := filepath.Join(
			directory,
			"missing.pem",
		)

		if _, err := LoadAuthorityFile(path); !errors.Is(
			err,
			ErrAuthorityFile,
		) {
			t.Fatal("expected missing file error")
		}
	})

	t.Run("malformed authority", func(t *testing.T) {
		path := filepath.Join(
			directory,
			"malformed.pem",
		)

		if err := os.WriteFile(
			path,
			[]byte("invalid PEM file"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		if _, err := LoadAuthorityFile(path); !errors.Is(
			err,
			ErrInvalidAuthority,
		) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("oversized authority file", func(t *testing.T) {
		path := filepath.Join(
			directory,
			"oversized.pem",
		)

		if err := os.WriteFile(
			path,
			make([]byte, MaxAuthorityFileBytes+1),
			0o600,
		); err != nil {
			t.Fatal(err)
		}

		if _, err := LoadAuthorityFile(path); !errors.Is(
			err,
			ErrAuthorityFile,
		) {
			t.Fatal("oversized authority file was accepted")
		}
	})

	t.Run("unsafe parent directory", func(t *testing.T) {
		parent := privateTestDirectory(t)

		if err := os.Chmod(parent, 0o755); err != nil {
			t.Fatal(err)
		}

		path := filepath.Join(
			parent,
			"agent-ca.pem",
		)

		if _, err := InitAuthorityFile(path); !errors.Is(
			err,
			ErrAuthorityFile,
		) {
			t.Fatal("unsafe directory was accepted")
		}
	})

	t.Run("symbolic link", func(t *testing.T) {
		original := filepath.Join(
			directory,
			"original.pem",
		)

		if _, err := InitAuthorityFile(original); err != nil {
			t.Fatal(err)
		}

		link := filepath.Join(
			directory,
			"linked.pem",
		)

		if err := os.Symlink(original, link); err != nil {
			t.Fatal(err)
		}

		if _, err := LoadAuthorityFile(link); !errors.Is(
			err,
			ErrAuthorityFile,
		) {
			t.Fatal("symbolic link was accepted")
		}

		if _, err := InitAuthorityFile(link); !errors.Is(
			err,
			ErrAuthorityFileExists,
		) {
			t.Fatal("symbolic link was overwritten")
		}
	})

	t.Run("symbolic parent directory", func(t *testing.T) {
		parent := privateTestDirectory(t)

		link := filepath.Join(
			directory,
			"linked-directory",
		)

		if err := os.Symlink(parent, link); err != nil {
			t.Fatal(err)
		}

		path := filepath.Join(
			link,
			"agent-ca.pem",
		)

		if _, err := InitAuthorityFile(path); !errors.Is(
			err,
			ErrAuthorityFile,
		) {
			t.Fatal("symbolic parent directory was accepted")
		}
	})
}

func TestAuthorityFileConcurrentInit(t *testing.T) {
	directory := privateTestDirectory(t)

	path := filepath.Join(
		directory,
		"agent-ca.pem",
	)

	const workers = 8

	start := make(chan struct{})
	results := make(chan error, workers)

	var wg sync.WaitGroup

	for range workers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			<-start

			_, err := InitAuthorityFile(path)

			results <- err
		}()
	}

	close(start)

	wg.Wait()
	close(results)

	created := 0

	for err := range results {
		switch {
		case err == nil:
			created++

		case errors.Is(
			err,
			ErrAuthorityFileExists,
		):
			// Another initializer successfully
			// published the authority first.

		default:
			t.Fatalf(
				"unexpected initialization error: %v",
				err,
			)
		}
	}

	if created != 1 {
		t.Fatalf(
			"expected exactly one authority, got %d",
			created,
		)
	}

	if _, err := LoadAuthorityFile(path); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Fatal("temporary authority files were not removed")
	}
}
