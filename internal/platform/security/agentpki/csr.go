package agentpki

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"slices"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

var (
	ErrInvalidCSR = errors.New(
		"invalid agent certificate signing request",
	)

	ErrKeyGeneration = errors.New(
		"agent key generation failed",
	)

	ErrCSRCreation = errors.New(
		"agent certificate signing request creation failed",
	)
)

// GenerateKeyAndCSR generates a new agent key pair
// and its certificate signing request.
func GenerateKeyAndCSR() (
	ed25519.PrivateKey,
	[]byte,
	error,
) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, ErrKeyGeneration
	}

	csr, err := CreateCSR(privateKey)
	if err != nil {
		clear(privateKey)
		return nil, nil, err
	}

	return privateKey, csr, nil
}

// CreateCSR creates a signing request for an existing key.
// The agent does not choose its own certificate identity.
func CreateCSR(
	privateKey ed25519.PrivateKey,
) ([]byte, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return nil, ErrCSRCreation
	}

	template := &x509.CertificateRequest{
		SignatureAlgorithm: x509.PureEd25519,
	}

	der, err := x509.CreateCertificateRequest(
		rand.Reader,
		template,
		privateKey,
	)
	if err != nil {
		return nil, ErrCSRCreation
	}

	if _, err := ParseCSR(der); err != nil {
		return nil, ErrCSRCreation
	}

	return der, nil
}

// ParseCSR validates the request and its proof of possession.
//
// Only the verified public key is returned. Identity and
// certificate permissions are assigned by the server.
func ParseCSR(
	der []byte,
) (ed25519.PublicKey, error) {
	if len(der) == 0 ||
		len(der) > protocol.MaxCSRBytes {
		return nil, ErrInvalidCSR
	}

	request, err := x509.ParseCertificateRequest(der)
	if err != nil {
		return nil, ErrInvalidCSR
	}

	publicKey, ok := request.PublicKey.(ed25519.PublicKey)
	if !ok ||
		len(publicKey) != ed25519.PublicKeySize ||
		request.SignatureAlgorithm != x509.PureEd25519 {
		return nil, ErrInvalidCSR
	}

	if err := request.CheckSignature(); err != nil {
		return nil, ErrInvalidCSR
	}

	// An empty ASN.1 subject is encoded as an empty sequence.
	if !bytes.Equal(
		request.RawSubject,
		[]byte{0x30, 0x00},
	) {
		return nil, ErrInvalidCSR
	}

	if len(request.Extensions) != 0 ||
		len(request.Attributes) != 0 ||
		len(request.DNSNames) != 0 ||
		len(request.EmailAddresses) != 0 ||
		len(request.IPAddresses) != 0 ||
		len(request.URIs) != 0 {
		return nil, ErrInvalidCSR
	}

	return slices.Clone(publicKey), nil
}
