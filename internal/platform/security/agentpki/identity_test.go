package agentpki

import (
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

func testCertificateIdentity() CertificateIdentity {
	return CertificateIdentity{
		Identity: protocol.Identity{
			WorkspaceID: uuid.MustParse(
				"550e8400-e29b-41d4-a716-446655440001",
			),
			TargetID: uuid.MustParse(
				"550e8400-e29b-41d4-a716-446655440002",
			),
			AgentID: uuid.MustParse(
				"550e8400-e29b-41d4-a716-446655440003",
			),
		},
		CredentialID: uuid.MustParse(
			"550e8400-e29b-41d4-a716-446655440004",
		),
	}
}

func TestCertificateIdentityRoundTrip(t *testing.T) {
	identity := testCertificateIdentity()

	uri, err := identity.URI()
	if err != nil {
		t.Fatal(err)
	}

	expected := "swellfin://agent/v1/" +
		identity.Identity.WorkspaceID.String() + "/" +
		identity.Identity.TargetID.String() + "/" +
		identity.Identity.AgentID.String() + "/" +
		identity.CredentialID.String()

	if uri.String() != expected {
		t.Fatalf(
			"unexpected identity URI: %s",
			uri,
		)
	}

	parsed, err := ParseIdentityURI(uri)
	if err != nil {
		t.Fatal(err)
	}

	if parsed != identity {
		t.Fatal("certificate identity changed")
	}
}

func TestCertificateIdentityValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*CertificateIdentity)
	}{
		{
			name: "missing workspace",
			mutate: func(i *CertificateIdentity) {
				i.Identity.WorkspaceID = uuid.Nil
			},
		},
		{
			name: "missing target",
			mutate: func(i *CertificateIdentity) {
				i.Identity.TargetID = uuid.Nil
			},
		},
		{
			name: "missing agent",
			mutate: func(i *CertificateIdentity) {
				i.Identity.AgentID = uuid.Nil
			},
		},
		{
			name: "missing credential",
			mutate: func(i *CertificateIdentity) {
				i.CredentialID = uuid.Nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			identity := testCertificateIdentity()
			tt.mutate(&identity)

			uri, err := identity.URI()

			if !errors.Is(
				err,
				ErrInvalidCertificateIdentity,
			) {
				t.Fatal("expected invalid identity error")
			}

			if uri != nil {
				t.Fatal("invalid identity returned URI")
			}
		})
	}
}

func TestParseIdentityURIValidation(t *testing.T) {
	identity := testCertificateIdentity()

	valid, err := identity.URI()
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		mutate func(*url.URL)
	}{
		{
			name: "foreign scheme",
			mutate: func(uri *url.URL) {
				uri.Scheme = "https"
			},
		},
		{
			name: "foreign host",
			mutate: func(uri *url.URL) {
				uri.Host = "other-agent"
			},
		},
		{
			name: "unexpected port",
			mutate: func(uri *url.URL) {
				uri.Host = "agent:443"
			},
		},
		{
			name: "user information",
			mutate: func(uri *url.URL) {
				uri.User = url.User("operator")
			},
		},
		{
			name: "opaque URI",
			mutate: func(uri *url.URL) {
				uri.Opaque = "unauthorized"
			},
		},
		{
			name: "encoded path",
			mutate: func(uri *url.URL) {
				uri.RawPath = strings.Replace(
					uri.Path,
					"/v1/",
					"/%761/",
					1,
				)
			},
		},
		{
			name: "query parameters",
			mutate: func(uri *url.URL) {
				uri.RawQuery = "role=admin"
			},
		},
		{
			name: "empty query",
			mutate: func(uri *url.URL) {
				uri.ForceQuery = true
			},
		},
		{
			name: "fragment",
			mutate: func(uri *url.URL) {
				uri.Fragment = "identity"
			},
		},
		{
			name: "unsupported identity version",
			mutate: func(uri *url.URL) {
				uri.Path = strings.Replace(
					uri.Path,
					"/v1/",
					"/v2/",
					1,
				)
			},
		},
		{
			name: "additional path segment",
			mutate: func(uri *url.URL) {
				uri.Path += "/admin"
			},
		},
		{
			name: "trailing slash",
			mutate: func(uri *url.URL) {
				uri.Path += "/"
			},
		},
		{
			name: "missing credential",
			mutate: func(uri *url.URL) {
				uri.Path = strings.TrimSuffix(
					uri.Path,
					"/"+identity.CredentialID.String(),
				)
			},
		},
		{
			name: "invalid UUID",
			mutate: func(uri *url.URL) {
				uri.Path = strings.Replace(
					uri.Path,
					identity.Identity.AgentID.String(),
					"invalid",
					1,
				)
			},
		},
		{
			name: "zero UUID",
			mutate: func(uri *url.URL) {
				uri.Path = strings.Replace(
					uri.Path,
					identity.Identity.WorkspaceID.String(),
					uuid.Nil.String(),
					1,
				)
			},
		},
		{
			name: "noncanonical uppercase UUID",
			mutate: func(uri *url.URL) {
				uri.Path = strings.Replace(
					uri.Path,
					identity.Identity.AgentID.String(),
					strings.ToUpper(
						identity.Identity.AgentID.String(),
					),
					1,
				)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uri := *valid
			tt.mutate(&uri)

			parsed, err := ParseIdentityURI(&uri)

			if !errors.Is(
				err,
				ErrInvalidCertificateIdentity,
			) {
				t.Fatalf(
					"expected invalid identity error, got %v",
					err,
				)
			}

			if parsed != (CertificateIdentity{}) {
				t.Fatal("invalid URI returned an identity")
			}
		})
	}
}

func TestIdentityFromCertificate(t *testing.T) {
	identity := testCertificateIdentity()

	uri, err := identity.URI()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("valid certificate identity", func(t *testing.T) {
		certificate := &x509.Certificate{
			URIs: []*url.URL{uri},
		}

		parsed, err := IdentityFromCertificate(
			certificate,
		)
		if err != nil {
			t.Fatal(err)
		}

		if parsed != identity {
			t.Fatal("unexpected certificate identity")
		}
	})

	tests := []struct {
		name        string
		certificate *x509.Certificate
	}{
		{
			name: "missing certificate",
		},
		{
			name:        "missing identity",
			certificate: &x509.Certificate{},
		},
		{
			name: "CA certificate",
			certificate: &x509.Certificate{
				IsCA: true,
				URIs: []*url.URL{uri},
			},
		},
		{
			name: "multiple URI identities",
			certificate: &x509.Certificate{
				URIs: []*url.URL{uri, uri},
			},
		},
		{
			name: "nil URI",
			certificate: &x509.Certificate{
				URIs: []*url.URL{nil},
			},
		},
		{
			name: "additional DNS identity",
			certificate: &x509.Certificate{
				URIs:     []*url.URL{uri},
				DNSNames: []string{"example.com"},
			},
		},
		{
			name: "additional email identity",
			certificate: &x509.Certificate{
				URIs:           []*url.URL{uri},
				EmailAddresses: []string{"agent@example.com"},
			},
		},
		{
			name: "additional IP identity",
			certificate: &x509.Certificate{
				URIs: []*url.URL{uri},
				IPAddresses: []net.IP{
					net.ParseIP("127.0.0.1"),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := IdentityFromCertificate(
				tt.certificate,
			)

			if !errors.Is(
				err,
				ErrInvalidCertificateIdentity,
			) {
				t.Fatalf(
					"expected invalid identity error, got %v",
					err,
				)
			}

			if parsed != (CertificateIdentity{}) {
				t.Fatal("invalid certificate returned identity")
			}
		})
	}
}
