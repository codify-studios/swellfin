package agentpki

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"time"
)

const AuthorityLifetime = 365 * 24 * time.Hour

var ErrAuthorityCreation = errors.New(
	"agent certificate authority creation failed",
)

// GenerateAuthority creates a dedicated, self-signed
// certificate authority for agent client authentication.
func GenerateAuthority() (*Authority, error) {
	publicKey, privateKey, err := ed25519.GenerateKey(
		rand.Reader,
	)
	if err != nil {
		return nil, ErrAuthorityCreation
	}
	defer clear(privateKey)

	notBefore := time.Now().
		UTC().
		Truncate(time.Second).
		Add(-CredentialClockSkew)

	template := &x509.Certificate{
		Subject: pkix.Name{
			CommonName: "swellfin Agent CA",
		},

		NotBefore: notBefore,
		NotAfter: notBefore.Add(
			AuthorityLifetime,
		),

		SignatureAlgorithm: x509.PureEd25519,

		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,

		KeyUsage: x509.KeyUsageCertSign |
			x509.KeyUsageCRLSign,

		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageClientAuth,
		},
	}

	der, err := x509.CreateCertificate(
		rand.Reader,
		template,
		template,
		publicKey,
		privateKey,
	)
	if err != nil {
		return nil, ErrAuthorityCreation
	}

	authority, err := NewAuthority(
		der,
		privateKey,
	)
	if err != nil {
		return nil, ErrAuthorityCreation
	}

	return authority, nil
}
