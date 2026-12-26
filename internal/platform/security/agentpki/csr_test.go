package agentpki

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"net/url"
	"testing"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

func TestGenerateKeyAndCSR(t *testing.T) {
	privateKey, der, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	if len(privateKey) != ed25519.PrivateKeySize {
		t.Fatal("invalid private key size")
	}

	publicKey, err := ParseCSR(der)
	if err != nil {
		t.Fatal(err)
	}

	expected := privateKey.Public().(ed25519.PublicKey)

	if !bytes.Equal(publicKey, expected) {
		t.Fatal("CSR public key does not match private key")
	}

	t.Log("creating a CSR from an existing key")

	secondCSR, err := CreateCSR(privateKey)
	if err != nil {
		t.Fatal(err)
	}

	secondPublicKey, err := ParseCSR(secondCSR)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(publicKey, secondPublicKey) {
		t.Fatal("public key changed")
	}

	t.Log("generating a separate machine identity")

	newPrivateKey, newCSR, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(newPrivateKey)

	newPublicKey, err := ParseCSR(newCSR)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(publicKey, newPublicKey) {
		t.Fatal("generated keys must be different")
	}
}

func createTestCSR(
	t *testing.T,
	template *x509.CertificateRequest,
	privateKey any,
) []byte {
	t.Helper()

	der, err := x509.CreateCertificateRequest(
		rand.Reader,
		template,
		privateKey,
	)
	if err != nil {
		t.Fatal(err)
	}

	return der
}

func TestParseCSRValidation(t *testing.T) {
	privateKey, validCSR, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	wrongKey, err := ecdsa.GenerateKey(
		elliptic.P256(),
		rand.Reader,
	)
	if err != nil {
		t.Fatal(err)
	}

	foreignAlgorithm := createTestCSR(
		t,
		&x509.CertificateRequest{},
		wrongKey,
	)

	tampered := bytes.Clone(validCSR)
	tampered[len(tampered)-1] ^= 0x01

	withSubject := createTestCSR(
		t,
		&x509.CertificateRequest{
			Subject: pkix.Name{
				CommonName: "unauthorized-agent",
			},
		},
		privateKey,
	)

	withDNS := createTestCSR(
		t,
		&x509.CertificateRequest{
			DNSNames: []string{
				"unauthorized.example.com",
			},
		},
		privateKey,
	)

	withURI := createTestCSR(
		t,
		&x509.CertificateRequest{
			URIs: []*url.URL{
				{
					Scheme: "swellfin",
					Host:   "agent",
					Path:   "/unauthorized",
				},
			},
		},
		privateKey,
	)

	withCAExtension := createTestCSR(
		t,
		&x509.CertificateRequest{
			ExtraExtensions: []pkix.Extension{
				{
					Id:       asn1.ObjectIdentifier{2, 5, 29, 19},
					Critical: true,
					Value: []byte{
						0x30, 0x03, 0x01, 0x01, 0xff,
					},
				},
			},
		},
		privateKey,
	)

	trailingDER := append(
		bytes.Clone(validCSR),
		0x00,
	)

	tests := []struct {
		name string
		der  []byte
	}{
		{
			name: "empty request",
		},
		{
			name: "malformed request",
			der:  []byte{1, 2, 3},
		},
		{
			name: "oversized request",
			der:  make([]byte, protocol.MaxCSRBytes+1),
		},
		{
			name: "tampered signature",
			der:  tampered,
		},
		{
			name: "unsupported key algorithm",
			der:  foreignAlgorithm,
		},
		{
			name: "client supplied subject",
			der:  withSubject,
		},
		{
			name: "client supplied DNS name",
			der:  withDNS,
		},
		{
			name: "client supplied URI identity",
			der:  withURI,
		},
		{
			name: "client requested CA privileges",
			der:  withCAExtension,
		},
		{
			name: "trailing DER data",
			der:  trailingDER,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			publicKey, err := ParseCSR(tt.der)

			if !errors.Is(err, ErrInvalidCSR) {
				t.Fatalf(
					"expected invalid CSR error, got %v",
					err,
				)
			}

			if publicKey != nil {
				t.Fatal("invalid CSR returned a public key")
			}
		})
	}
}

func TestCreateCSRInvalidKey(t *testing.T) {
	tests := []struct {
		name string
		key  ed25519.PrivateKey
	}{
		{
			name: "missing private key",
		},
		{
			name: "short private key",
			key:  make(ed25519.PrivateKey, 31),
		},
		{
			name: "oversized private key",
			key: make(
				ed25519.PrivateKey,
				ed25519.PrivateKeySize+1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			der, err := CreateCSR(tt.key)

			if !errors.Is(err, ErrCSRCreation) {
				t.Fatalf(
					"expected CSR creation error, got %v",
					err,
				)
			}

			if der != nil {
				t.Fatal("invalid key returned a CSR")
			}
		})
	}
}
