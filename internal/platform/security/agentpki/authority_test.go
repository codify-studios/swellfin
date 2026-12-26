package agentpki

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"testing"
	"time"
)

func createTestCA(
	t *testing.T,
	configure func(*x509.Certificate),
) ([]byte, ed25519.PrivateKey) {
	t.Helper()

	publicKey, privateKey, err := ed25519.GenerateKey(
		rand.Reader,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		clear(privateKey)
	})

	now := time.Now().UTC().Truncate(time.Second)

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),

		Subject: pkix.Name{
			CommonName: "swellfin Test Agent CA",
		},

		NotBefore: now.Add(-time.Hour),
		NotAfter:  now.Add(30 * 24 * time.Hour),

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

	if configure != nil {
		configure(template)
	}

	der, err := x509.CreateCertificate(
		rand.Reader,
		template,
		template,
		publicKey,
		privateKey,
	)
	if err != nil {
		t.Fatal(err)
	}

	return der, privateKey
}

func newTestAuthority(t *testing.T) *Authority {
	t.Helper()

	der, privateKey := createTestCA(t, nil)

	authority, err := NewAuthority(
		der,
		privateKey,
	)
	if err != nil {
		t.Fatal(err)
	}

	return authority
}

func TestAuthorityIssue(t *testing.T) {
	authority := newTestAuthority(t)
	identity := testCertificateIdentity()

	privateKey, csr, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	now := time.Now().UTC().Truncate(time.Second)

	t.Log("issuing a scoped agent client certificate")

	issued, err := authority.Issue(
		csr,
		identity,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	certificate, err := x509.ParseCertificate(
		issued.CertificateDER,
	)
	if err != nil {
		t.Fatal(err)
	}

	parsedIdentity, err := IdentityFromCertificate(
		certificate,
	)
	if err != nil {
		t.Fatal(err)
	}

	if parsedIdentity != identity {
		t.Fatal("issued identity mismatch")
	}

	if certificate.IsCA ||
		!certificate.BasicConstraintsValid {
		t.Fatal("invalid agent certificate constraints")
	}

	if certificate.KeyUsage !=
		x509.KeyUsageDigitalSignature {
		t.Fatal("unexpected certificate key usage")
	}

	if len(certificate.ExtKeyUsage) != 1 ||
		certificate.ExtKeyUsage[0] !=
			x509.ExtKeyUsageClientAuth {
		t.Fatal("unexpected extended key usage")
	}

	publicKey, ok := certificate.PublicKey.(ed25519.PublicKey)
	if !ok {
		t.Fatal("unexpected public key algorithm")
	}

	if !bytes.Equal(
		publicKey,
		privateKey.Public().(ed25519.PublicKey),
	) {
		t.Fatal("certificate public key mismatch")
	}

	expectedSerial := new(big.Int).SetBytes(
		identity.CredentialID[:],
	)

	if certificate.SerialNumber.Cmp(
		expectedSerial,
	) != 0 {
		t.Fatal("certificate serial number mismatch")
	}

	if !issued.NotBefore.Equal(
		now.Add(-CredentialClockSkew),
	) {
		t.Fatal("unexpected validity start")
	}

	if issued.ExpiresAt.Sub(
		issued.NotBefore,
	) != CredentialLifetime {
		t.Fatal("unexpected certificate lifetime")
	}

	if issued.Fingerprint != sha256.Sum256(
		certificate.Raw,
	) {
		t.Fatal("certificate fingerprint mismatch")
	}

	if issued.PublicKeyFingerprint != sha256.Sum256(
		certificate.RawSubjectPublicKeyInfo,
	) {
		t.Fatal("public key fingerprint mismatch")
	}

	if issued.IssuerFingerprint != sha256.Sum256(
		authority.CertificateDER(),
	) {
		t.Fatal("issuer fingerprint mismatch")
	}

	t.Log("verifying client authentication")

	_, err = certificate.Verify(
		x509.VerifyOptions{
			Roots:       authority.ClientCAPool(),
			CurrentTime: now,
			KeyUsages: []x509.ExtKeyUsage{
				x509.ExtKeyUsageClientAuth,
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("rejecting server authentication")

	_, err = certificate.Verify(
		x509.VerifyOptions{
			Roots:       authority.ClientCAPool(),
			CurrentTime: now,
			KeyUsages: []x509.ExtKeyUsage{
				x509.ExtKeyUsageServerAuth,
			},
		},
	)
	if err == nil {
		t.Fatal("agent certificate accepted for server authentication")
	}

	t.Log("rejecting a foreign trust anchor")

	foreign := newTestAuthority(t)

	_, err = certificate.Verify(
		x509.VerifyOptions{
			Roots:       foreign.ClientCAPool(),
			CurrentTime: now,
			KeyUsages: []x509.ExtKeyUsage{
				x509.ExtKeyUsageClientAuth,
			},
		},
	)
	if err == nil {
		t.Fatal("foreign authority accepted")
	}

	t.Log("rejecting an expired certificate")

	_, err = certificate.Verify(
		x509.VerifyOptions{
			Roots: authority.ClientCAPool(),

			CurrentTime: issued.ExpiresAt.Add(time.Second),

			KeyUsages: []x509.ExtKeyUsage{
				x509.ExtKeyUsageClientAuth,
			},
		},
	)
	if err == nil {
		t.Fatal("expired certificate accepted")
	}
}

func TestNewAuthorityValidation(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*x509.Certificate)
		wantErr   error
	}{
		{
			name: "non-CA certificate",
			configure: func(c *x509.Certificate) {
				c.IsCA = false
				c.MaxPathLenZero = false
			},
			wantErr: ErrInvalidAuthority,
		},
		{
			name: "missing signing permission",
			configure: func(c *x509.Certificate) {
				c.KeyUsage = x509.KeyUsageDigitalSignature
			},
			wantErr: ErrInvalidAuthority,
		},
		{
			name: "unrestricted CA path length",
			configure: func(c *x509.Certificate) {
				c.MaxPathLenZero = false
			},
			wantErr: ErrInvalidAuthority,
		},
		{
			name: "missing extended key usage",
			configure: func(c *x509.Certificate) {
				c.ExtKeyUsage = nil
			},
			wantErr: ErrInvalidAuthority,
		},
		{
			name: "server authentication authority",
			configure: func(c *x509.Certificate) {
				c.ExtKeyUsage = []x509.ExtKeyUsage{
					x509.ExtKeyUsageServerAuth,
				}
			},
			wantErr: ErrInvalidAuthority,
		},
		{
			name: "expired authority",
			configure: func(c *x509.Certificate) {
				c.NotBefore = time.Now().Add(-24 * time.Hour)
				c.NotAfter = time.Now().Add(-time.Hour)
			},
			wantErr: ErrAuthorityUnavailable,
		},
		{
			name: "not yet valid authority",
			configure: func(c *x509.Certificate) {
				c.NotBefore = time.Now().Add(time.Hour)
			},
			wantErr: ErrAuthorityUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			der, privateKey := createTestCA(
				t,
				tt.configure,
			)

			authority, err := NewAuthority(
				der,
				privateKey,
			)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"expected %v, got %v",
					tt.wantErr,
					err,
				)
			}

			if authority != nil {
				t.Fatal("invalid CA was initialized")
			}
		})
	}
}

func TestAuthorityKeyMismatch(t *testing.T) {
	der, privateKey := createTestCA(t, nil)

	_, foreignKey, err := ed25519.GenerateKey(
		rand.Reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(foreignKey)

	tests := []struct {
		name string
		der  []byte
		key  ed25519.PrivateKey
	}{
		{
			name: "foreign private key",
			der:  der,
			key:  foreignKey,
		},
		{
			name: "missing private key",
			der:  der,
		},
		{
			name: "malformed CA certificate",
			der:  []byte{1, 2, 3},
			key:  privateKey,
		},
		{
			name: "invalid private key length",
			der:  der,
			key:  make(ed25519.PrivateKey, 31),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			authority, err := NewAuthority(
				tt.der,
				tt.key,
			)

			if !errors.Is(
				err,
				ErrInvalidAuthority,
			) {
				t.Fatal("expected invalid authority error")
			}

			if authority != nil {
				t.Fatal("unexpected authority")
			}
		})
	}
}

func TestAuthorityIssueRejection(t *testing.T) {
	authority := newTestAuthority(t)

	privateKey, csr, err := GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(privateKey)

	now := time.Now()

	identity := testCertificateIdentity()

	tests := []struct {
		name      string
		authority *Authority
		csr       []byte
		identity  CertificateIdentity
		now       time.Time
		wantErr   error
	}{
		{
			name:     "missing authority",
			csr:      csr,
			identity: identity,
			now:      now,
			wantErr:  ErrAuthorityUnavailable,
		},
		{
			name:      "invalid CSR",
			authority: authority,
			csr:       []byte{1, 2, 3},
			identity:  identity,
			now:       now,
			wantErr:   ErrInvalidCSR,
		},
		{
			name:      "invalid machine identity",
			authority: authority,
			csr:       csr,
			now:       now,
			wantErr:   ErrInvalidCertificateIdentity,
		},
		{
			name:      "missing server time",
			authority: authority,
			csr:       csr,
			identity:  identity,
			wantErr:   ErrAuthorityUnavailable,
		},
		{
			name:      "authority expires before credential",
			authority: authority,
			csr:       csr,
			identity:  identity,
			now: authority.certificate.NotAfter.Add(
				-time.Hour,
			),
			wantErr: ErrAuthorityUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			issued, err := tt.authority.Issue(
				tt.csr,
				tt.identity,
				tt.now,
			)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"expected %v, got %v",
					tt.wantErr,
					err,
				)
			}

			if issued.CertificateDER != nil {
				t.Fatal("invalid request returned a certificate")
			}
		})
	}
}
