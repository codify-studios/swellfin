package agentpki

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"math/big"
	"time"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

var ErrInvalidClientCertificate = errors.New(
	"invalid agent client certificate",
)

type VerifiedCredential struct {
	Identity             CertificateIdentity
	Fingerprint          [sha256.Size]byte
	PublicKeyFingerprint [sha256.Size]byte
	IssuerFingerprint    [sha256.Size]byte
	NotBefore            time.Time
	ExpiresAt            time.Time
}

func (a *Authority) VerifyClientCertificate(
	der []byte,
	now time.Time,
) (VerifiedCredential, error) {
	if a == nil ||
		a.certificate == nil ||
		now.IsZero() {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	if len(der) == 0 ||
		len(der) > protocol.MaxCertificateBytes {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	if certificate.IsCA ||
		!certificate.BasicConstraintsValid ||
		certificate.PublicKeyAlgorithm != x509.Ed25519 ||
		certificate.SignatureAlgorithm != x509.PureEd25519 {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	publicKey, ok := certificate.PublicKey.(ed25519.PublicKey)
	if !ok || len(publicKey) != ed25519.PublicKeySize {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	if certificate.KeyUsage != x509.KeyUsageDigitalSignature {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	if len(certificate.ExtKeyUsage) != 1 ||
		certificate.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(certificate.UnknownExtKeyUsage) != 0 ||
		len(certificate.UnhandledCriticalExtensions) != 0 {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	if !bytes.Equal(
		certificate.RawSubject,
		[]byte{0x30, 0x00},
	) {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	if now.Before(certificate.NotBefore) ||
		!now.Before(certificate.NotAfter) ||
		certificate.NotAfter.Sub(certificate.NotBefore) >
			CredentialLifetime {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	identity, err := IdentityFromCertificate(certificate)
	if err != nil {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	expectedSerial := new(big.Int).SetBytes(
		identity.CredentialID[:],
	)

	if certificate.SerialNumber == nil ||
		certificate.SerialNumber.Cmp(expectedSerial) != 0 {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	chains, err := certificate.Verify(
		x509.VerifyOptions{
			Roots:       a.ClientCAPool(),
			CurrentTime: now,
			KeyUsages: []x509.ExtKeyUsage{
				x509.ExtKeyUsageClientAuth,
			},
		},
	)
	if err != nil {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	trusted := false

	for _, chain := range chains {
		if len(chain) == 2 &&
			chain[0].Equal(certificate) &&
			chain[1].Equal(a.certificate) {
			trusted = true
			break
		}
	}

	if !trusted {
		return VerifiedCredential{}, ErrInvalidClientCertificate
	}

	return VerifiedCredential{
		Identity: identity,
		Fingerprint: sha256.Sum256(
			certificate.Raw,
		),
		PublicKeyFingerprint: sha256.Sum256(
			certificate.RawSubjectPublicKeyInfo,
		),
		IssuerFingerprint: sha256.Sum256(
			a.certificate.Raw,
		),
		NotBefore: certificate.NotBefore,
		ExpiresAt: certificate.NotAfter,
	}, nil
}
