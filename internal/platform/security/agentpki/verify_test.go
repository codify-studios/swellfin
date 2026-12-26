package agentpki

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

func TestVerifyClientCertificate(t *testing.T) {
	authority, err := GenerateAuthority()
	if err != nil {
		t.Fatal(err)
	}

	privateKey, csr, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	identity := testCertificateIdentity()
	now := time.Now().UTC().Truncate(time.Second)

	issued, err := authority.Issue(csr, identity, now)
	if err != nil {
		t.Fatal(err)
	}

	verified, err := authority.VerifyClientCertificate(
		issued.CertificateDER,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if verified.Identity != identity {
		t.Fatal("unexpected certificate identity")
	}

	if verified.Fingerprint != issued.Fingerprint {
		t.Fatal("unexpected certificate fingerprint")
	}

	if verified.PublicKeyFingerprint !=
		issued.PublicKeyFingerprint {
		t.Fatal("unexpected public key fingerprint")
	}

	if verified.IssuerFingerprint != issued.IssuerFingerprint {
		t.Fatal("unexpected issuer fingerprint")
	}

	if !verified.NotBefore.Equal(issued.NotBefore) {
		t.Fatal("unexpected certificate start time")
	}

	if !verified.ExpiresAt.Equal(issued.ExpiresAt) {
		t.Fatal("unexpected certificate expiration")
	}
}

func TestVerifyClientCertificateRejection(t *testing.T) {
	authority, err := GenerateAuthority()
	if err != nil {
		t.Fatal(err)
	}

	foreignAuthority, err := GenerateAuthority()
	if err != nil {
		t.Fatal(err)
	}

	privateKey, csr, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	identity := testCertificateIdentity()
	now := time.Now().UTC().Truncate(time.Second)

	issued, err := authority.Issue(csr, identity, now)
	if err != nil {
		t.Fatal(err)
	}

	foreign, err := foreignAuthority.Issue(csr, identity, now)
	if err != nil {
		t.Fatal(err)
	}

	tampered := append([]byte(nil), issued.CertificateDER...)
	tampered[len(tampered)-1] ^= 0x01

	trailingData := append(
		append([]byte(nil), issued.CertificateDER...),
		0x00,
	)

	tests := []struct {
		name      string
		authority *Authority
		der       []byte
		now       time.Time
	}{
		{
			"missing authority",
			nil,
			issued.CertificateDER,
			now,
		},
		{
			"missing server time",
			authority,
			issued.CertificateDER,
			time.Time{},
		},
		{
			"empty certificate",
			authority,
			nil,
			now,
		},
		{
			"malformed certificate",
			authority,
			[]byte("invalid certificate"),
			now,
		},
		{
			"oversized certificate",
			authority,
			make([]byte, protocol.MaxCertificateBytes+1),
			now,
		},
		{
			"foreign authority",
			authority,
			foreign.CertificateDER,
			now,
		},
		{
			"tampered signature",
			authority,
			tampered,
			now,
		},
		{
			"trailing DER data",
			authority,
			trailingData,
			now,
		},
		{
			"not yet valid",
			authority,
			issued.CertificateDER,
			issued.NotBefore.Add(-time.Second),
		},
		{
			"expiration boundary",
			authority,
			issued.CertificateDER,
			issued.ExpiresAt,
		},
		{
			"expired certificate",
			authority,
			issued.CertificateDER,
			issued.ExpiresAt.Add(time.Second),
		},
		{
			"CA certificate",
			authority,
			authority.CertificateDER(),
			now,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verified, err := test.authority.
				VerifyClientCertificate(
					test.der,
					test.now,
				)

			if !errors.Is(err, ErrInvalidClientCertificate) {
				t.Fatalf("unexpected error: %v", err)
			}

			if verified != (VerifiedCredential{}) {
				t.Fatal("rejected certificate returned a credential")
			}
		})
	}
}

func TestVerifyClientCertificateProfile(t *testing.T) {
	authority, err := GenerateAuthority()
	if err != nil {
		t.Fatal(err)
	}

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	identity := testCertificateIdentity()

	identityURI, err := identity.URI()
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)

	tests := []struct {
		name      string
		configure func(*x509.Certificate)
	}{
		{
			"CA privileges",
			func(cert *x509.Certificate) {
				cert.IsCA = true
				cert.KeyUsage |= x509.KeyUsageCertSign
			},
		},
		{
			"missing basic constraints",
			func(cert *x509.Certificate) {
				cert.BasicConstraintsValid = false
			},
		},
		{
			"server authentication",
			func(cert *x509.Certificate) {
				cert.ExtKeyUsage = []x509.ExtKeyUsage{
					x509.ExtKeyUsageServerAuth,
				}
			},
		},
		{
			"missing extended key usage",
			func(cert *x509.Certificate) {
				cert.ExtKeyUsage = nil
			},
		},
		{
			"additional extended key usage",
			func(cert *x509.Certificate) {
				cert.ExtKeyUsage = append(
					cert.ExtKeyUsage,
					x509.ExtKeyUsageServerAuth,
				)
			},
		},
		{
			"additional key usage",
			func(cert *x509.Certificate) {
				cert.KeyUsage |= x509.KeyUsageKeyEncipherment
			},
		},
		{
			"unexpected subject",
			func(cert *x509.Certificate) {
				cert.Subject = pkix.Name{
					CommonName: "unexpected-agent",
				}
			},
		},
		{
			"unexpected serial number",
			func(cert *x509.Certificate) {
				cert.SerialNumber = big.NewInt(1)
			},
		},
		{
			"missing identity",
			func(cert *x509.Certificate) {
				cert.URIs = nil
			},
		},
		{
			"additional DNS identity",
			func(cert *x509.Certificate) {
				cert.DNSNames = []string{"example.com"}
			},
		},
		{
			"multiple URI identities",
			func(cert *x509.Certificate) {
				cert.URIs = append(cert.URIs, identityURI)
			},
		},
		{
			"excessive lifetime",
			func(cert *x509.Certificate) {
				cert.NotAfter = cert.NotBefore.
					Add(CredentialLifetime + time.Second)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			notBefore := now.Add(-time.Minute)

			template := &x509.Certificate{
				SerialNumber: new(big.Int).SetBytes(
					identity.CredentialID[:],
				),
				SignatureAlgorithm:    x509.PureEd25519,
				NotBefore:             notBefore,
				NotAfter:              notBefore.Add(CredentialLifetime),
				BasicConstraintsValid: true,
				KeyUsage:              x509.KeyUsageDigitalSignature,
				ExtKeyUsage: []x509.ExtKeyUsage{
					x509.ExtKeyUsageClientAuth,
				},
				URIs: []*url.URL{identityURI},
			}

			test.configure(template)

			der, err := x509.CreateCertificate(
				rand.Reader,
				template,
				authority.certificate,
				publicKey,
				authority.privateKey,
			)
			if err != nil {
				t.Fatal(err)
			}

			verified, err := authority.VerifyClientCertificate(
				der,
				now,
			)

			if !errors.Is(err, ErrInvalidClientCertificate) {
				t.Fatalf("unexpected error: %v", err)
			}

			if verified != (VerifiedCredential{}) {
				t.Fatal("rejected certificate returned a credential")
			}
		})
	}
}
