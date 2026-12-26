package agentpki

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"errors"
	"log/slog"
	"math/big"
	"net/url"
	"slices"
	"time"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

const (
	CredentialLifetime  = 24 * time.Hour
	CredentialClockSkew = time.Minute
)

var (
	ErrInvalidAuthority = errors.New(
		"invalid agent certificate authority",
	)

	ErrAuthorityUnavailable = errors.New(
		"agent certificate authority unavailable",
	)

	ErrCertificateIssuance = errors.New(
		"agent certificate issuance failed",
	)
)

type Authority struct {
	certificate *x509.Certificate
	privateKey  ed25519.PrivateKey
}

func (a *Authority) String() string {
	return "[agent certificate authority]"
}

func (a *Authority) GoString() string {
	return a.String()
}

func (a *Authority) LogValue() slog.Value {
	return slog.StringValue(a.String())
}

type IssuedCredential struct {
	CertificateDER       []byte
	Fingerprint          [sha256.Size]byte
	PublicKeyFingerprint [sha256.Size]byte
	IssuerFingerprint    [sha256.Size]byte
	NotBefore            time.Time
	ExpiresAt            time.Time
}

// NewAuthority loads and validates the dedicated agent CA.
//
// The private key must match the self-signed CA certificate.
func NewAuthority(
	certificateDER []byte,
	privateKey ed25519.PrivateKey,
) (*Authority, error) {
	if len(certificateDER) == 0 ||
		len(certificateDER) > protocol.MaxCertificateBytes ||
		len(privateKey) != ed25519.PrivateKeySize {
		return nil, ErrInvalidAuthority
	}

	certificate, err := x509.ParseCertificate(
		bytes.Clone(certificateDER),
	)
	if err != nil {
		return nil, ErrInvalidAuthority
	}

	if !certificate.IsCA ||
		!certificate.BasicConstraintsValid ||
		!certificate.MaxPathLenZero ||
		certificate.MaxPathLen != 0 ||
		certificate.KeyUsage&x509.KeyUsageCertSign == 0 ||
		certificate.SignatureAlgorithm != x509.PureEd25519 ||
		len(certificate.UnhandledCriticalExtensions) != 0 {
		return nil, ErrInvalidAuthority
	}

	if len(certificate.ExtKeyUsage) != 1 ||
		certificate.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(certificate.UnknownExtKeyUsage) != 0 {
		return nil, ErrInvalidAuthority
	}

	publicKey, ok := certificate.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, ErrInvalidAuthority
	}

	derived := ed25519.NewKeyFromSeed(
		privateKey[:ed25519.SeedSize],
	)
	defer clear(derived)

	if subtle.ConstantTimeCompare(
		privateKey,
		derived,
	) != 1 {
		return nil, ErrInvalidAuthority
	}

	if !bytes.Equal(
		publicKey,
		derived.Public().(ed25519.PublicKey),
	) {
		return nil, ErrInvalidAuthority
	}

	if !bytes.Equal(
		certificate.RawIssuer,
		certificate.RawSubject,
	) {
		return nil, ErrInvalidAuthority
	}

	if err := certificate.CheckSignatureFrom(
		certificate,
	); err != nil {
		return nil, ErrInvalidAuthority
	}

	now := time.Now()

	if now.Before(certificate.NotBefore) ||
		!now.Before(certificate.NotAfter) {
		return nil, ErrAuthorityUnavailable
	}

	return &Authority{
		certificate: certificate,
		privateKey:  slices.Clone(derived),
	}, nil
}

// CertificateDER returns a copy of the public CA certificate.
func (a *Authority) CertificateDER() []byte {
	if a == nil || a.certificate == nil {
		return nil
	}

	return bytes.Clone(a.certificate.Raw)
}

// ClientCAPool returns only the dedicated agent trust anchor.
func (a *Authority) ClientCAPool() *x509.CertPool {
	pool := x509.NewCertPool()

	if a != nil && a.certificate != nil {
		pool.AddCert(a.certificate)
	}

	return pool
}

// Issue creates a short-lived client certificate for a
// server-authorized machine identity.
//
// The supplied time must originate from the server.
func (a *Authority) Issue(
	csr []byte,
	identity CertificateIdentity,
	now time.Time,
) (IssuedCredential, error) {
	var empty IssuedCredential

	if a == nil ||
		a.certificate == nil ||
		len(a.privateKey) != ed25519.PrivateKeySize ||
		now.IsZero() {
		return empty, ErrAuthorityUnavailable
	}

	uri, err := identity.URI()
	if err != nil {
		return empty, err
	}

	publicKey, err := ParseCSR(csr)
	if err != nil {
		return empty, err
	}

	now = now.UTC()

	if now.Before(a.certificate.NotBefore) ||
		!now.Before(a.certificate.NotAfter) {
		return empty, ErrAuthorityUnavailable
	}

	notBefore := now.Truncate(time.Second).
		Add(-CredentialClockSkew)

	if notBefore.Before(a.certificate.NotBefore) {
		notBefore = a.certificate.NotBefore
	}

	expiresAt := notBefore.Add(CredentialLifetime)

	if expiresAt.After(a.certificate.NotAfter) {
		return empty, ErrAuthorityUnavailable
	}

	template := &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(
			identity.CredentialID[:],
		),

		NotBefore: notBefore,
		NotAfter:  expiresAt,

		SignatureAlgorithm: x509.PureEd25519,

		BasicConstraintsValid: true,
		IsCA:                  false,

		KeyUsage: x509.KeyUsageDigitalSignature,

		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageClientAuth,
		},

		URIs: []*url.URL{uri},
	}

	der, err := x509.CreateCertificate(
		rand.Reader,
		template,
		a.certificate,
		publicKey,
		a.privateKey,
	)
	if err != nil {
		return empty, ErrCertificateIssuance
	}

	if len(der) > protocol.MaxCertificateBytes {
		return empty, ErrCertificateIssuance
	}

	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return empty, ErrCertificateIssuance
	}

	if _, err := certificate.Verify(
		x509.VerifyOptions{
			Roots:       a.ClientCAPool(),
			CurrentTime: now,
			KeyUsages: []x509.ExtKeyUsage{
				x509.ExtKeyUsageClientAuth,
			},
		},
	); err != nil {
		return empty, ErrCertificateIssuance
	}

	issuedIdentity, err := IdentityFromCertificate(
		certificate,
	)
	if err != nil || issuedIdentity != identity {
		return empty, ErrCertificateIssuance
	}

	return IssuedCredential{
		CertificateDER: der,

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
