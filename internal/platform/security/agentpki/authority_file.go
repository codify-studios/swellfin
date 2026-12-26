package agentpki

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

const MaxAuthorityFileBytes = 64 * 1024

var (
	ErrAuthorityFile = errors.New(
		"agent authority file operation failed",
	)

	ErrAuthorityFileExists = errors.New(
		"agent authority file already exists",
	)
)

func openPrivateDirectory(
	path string,
) (*os.Root, string, error) {
	if !filepath.IsAbs(path) ||
		filepath.Clean(path) != path {
		return nil, "", ErrAuthorityFile
	}

	directory := filepath.Dir(path)
	name := filepath.Base(path)

	if !filepath.IsLocal(name) || name == "." {
		return nil, "", ErrAuthorityFile
	}

	info, err := os.Lstat(directory)
	if err != nil ||
		!info.IsDir() ||
		info.Mode().Perm()&0o077 != 0 {
		return nil, "", ErrAuthorityFile
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, "", ErrAuthorityFile
	}

	opened, err := root.Stat(".")
	if err != nil ||
		!os.SameFile(info, opened) ||
		!opened.IsDir() ||
		opened.Mode().Perm()&0o077 != 0 {
		_ = root.Close()
		return nil, "", ErrAuthorityFile
	}

	return root, name, nil
}

func isPrivateAuthorityFile(
	info os.FileInfo,
) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}

	mode := info.Mode().Perm()

	return (mode == 0o600 || mode == 0o400) &&
		info.Size() > 0 &&
		info.Size() <= MaxAuthorityFileBytes
}

func encodeAuthority(
	authority *Authority,
) ([]byte, error) {
	if authority == nil ||
		authority.certificate == nil {
		return nil, ErrInvalidAuthority
	}

	keyDER, err := x509.MarshalPKCS8PrivateKey(
		authority.privateKey,
	)
	if err != nil {
		return nil, ErrAuthorityFile
	}
	defer clear(keyDER)

	var buffer bytes.Buffer

	if err := pem.Encode(
		&buffer,
		&pem.Block{
			Type:  "CERTIFICATE",
			Bytes: authority.CertificateDER(),
		},
	); err != nil {
		return nil, ErrAuthorityFile
	}

	if err := pem.Encode(
		&buffer,
		&pem.Block{
			Type:  "PRIVATE KEY",
			Bytes: keyDER,
		},
	); err != nil {
		clear(buffer.Bytes())
		return nil, ErrAuthorityFile
	}

	return buffer.Bytes(), nil
}

func decodePEMBlock(
	data []byte,
	expectedType string,
) (*pem.Block, []byte, error) {
	data = bytes.TrimSpace(data)

	block, rest := pem.Decode(data)

	if block == nil {
		return nil, nil, ErrInvalidAuthority
	}

	if block.Type != expectedType ||
		len(block.Headers) != 0 {
		clear(block.Bytes)
		return nil, nil, ErrInvalidAuthority
	}

	canonical := pem.EncodeToMemory(block)
	defer clear(canonical)

	consumed := data[:len(data)-len(rest)]

	if !bytes.Equal(
		bytes.TrimSpace(consumed),
		bytes.TrimSpace(canonical),
	) {
		clear(block.Bytes)
		return nil, nil, ErrInvalidAuthority
	}

	return block, rest, nil
}

func decodeAuthority(
	data []byte,
) (*Authority, error) {
	certificate, rest, err := decodePEMBlock(
		data,
		"CERTIFICATE",
	)
	if err != nil {
		return nil, err
	}

	keyBlock, rest, err := decodePEMBlock(
		rest,
		"PRIVATE KEY",
	)
	if err != nil {
		return nil, err
	}
	defer clear(keyBlock.Bytes)

	if len(bytes.TrimSpace(rest)) != 0 {
		return nil, ErrInvalidAuthority
	}

	parsedKey, err := x509.ParsePKCS8PrivateKey(
		keyBlock.Bytes,
	)
	if err != nil {
		return nil, ErrInvalidAuthority
	}

	privateKey, ok := parsedKey.(ed25519.PrivateKey)
	if !ok {
		return nil, ErrInvalidAuthority
	}
	defer clear(privateKey)

	return NewAuthority(
		certificate.Bytes,
		privateKey,
	)
}

// InitAuthorityFile creates a new persistent agent CA.
//
// Existing destination files are never overwritten.
func InitAuthorityFile(
	path string,
) (*Authority, error) {
	root, name, err := openPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	if _, err := root.Lstat(name); err == nil {
		return nil, ErrAuthorityFileExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, ErrAuthorityFile
	}

	authority, err := GenerateAuthority()
	if err != nil {
		return nil, err
	}

	success := false

	defer func() {
		if !success {
			clear(authority.privateKey)
		}
	}()

	data, err := encodeAuthority(authority)
	if err != nil {
		return nil, err
	}
	defer clear(data)

	tempName := ".authority-" +
		uuid.NewString() + ".tmp"

	file, err := root.OpenFile(
		tempName,
		os.O_CREATE|os.O_EXCL|os.O_WRONLY,
		0o600,
	)
	if err != nil {
		return nil, ErrAuthorityFile
	}

	defer func() {
		_ = file.Close()
		_ = root.Remove(tempName)
	}()

	if _, err := file.Write(data); err != nil {
		return nil, ErrAuthorityFile
	}

	if err := file.Sync(); err != nil {
		return nil, ErrAuthorityFile
	}

	if err := file.Close(); err != nil {
		return nil, ErrAuthorityFile
	}

	// Creating a hard link publishes the complete file
	// without replacing an existing destination.
	if err := root.Link(tempName, name); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrAuthorityFileExists
		}

		return nil, ErrAuthorityFile
	}

	if err := root.Remove(tempName); err != nil {
		return nil, ErrAuthorityFile
	}

	directory, err := root.Open(".")
	if err != nil {
		return nil, ErrAuthorityFile
	}
	defer directory.Close()

	if err := directory.Sync(); err != nil {
		return nil, ErrAuthorityFile
	}

	success = true

	return authority, nil
}

// LoadAuthorityFile loads an existing CA from a protected,
// regular file and validates its certificate and private key.
func LoadAuthorityFile(
	path string,
) (*Authority, error) {
	root, name, err := openPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	info, err := root.Lstat(name)
	if err != nil || !isPrivateAuthorityFile(info) {
		return nil, ErrAuthorityFile
	}

	file, err := root.Open(name)
	if err != nil {
		return nil, ErrAuthorityFile
	}
	defer file.Close()

	opened, err := file.Stat()
	if err != nil ||
		!isPrivateAuthorityFile(opened) ||
		!os.SameFile(info, opened) {
		return nil, ErrAuthorityFile
	}

	data, err := io.ReadAll(
		io.LimitReader(
			file,
			MaxAuthorityFileBytes+1,
		),
	)
	defer clear(data)

	if err != nil ||
		len(data) == 0 ||
		len(data) > MaxAuthorityFileBytes {
		return nil, ErrAuthorityFile
	}

	return decodeAuthority(data)
}
