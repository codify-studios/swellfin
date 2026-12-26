package agentpki

import (
	"crypto/x509"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
)

const (
	identityScheme = "swellfin"
	identityHost   = "agent"
)

var ErrInvalidCertificateIdentity = errors.New(
	"invalid agent certificate identity",
)

type CertificateIdentity struct {
	Identity     protocol.Identity
	CredentialID uuid.UUID
}

func (i CertificateIdentity) Validate() error {
	if err := i.Identity.Validate(); err != nil {
		return ErrInvalidCertificateIdentity
	}

	if i.CredentialID == uuid.Nil {
		return ErrInvalidCertificateIdentity
	}

	return nil
}

// URI returns the canonical identity URI for the
// certificate's Subject Alternative Name.
func (i CertificateIdentity) URI() (*url.URL, error) {
	if err := i.Validate(); err != nil {
		return nil, err
	}

	return &url.URL{
		Scheme: identityScheme,
		Host:   identityHost,
		Path: "/v1/" +
			i.Identity.WorkspaceID.String() + "/" +
			i.Identity.TargetID.String() + "/" +
			i.Identity.AgentID.String() + "/" +
			i.CredentialID.String(),
	}, nil
}

// ParseIdentityURI accepts only the canonical swellfin
// machine identity format.
func ParseIdentityURI(
	uri *url.URL,
) (CertificateIdentity, error) {
	var empty CertificateIdentity

	if uri == nil ||
		uri.Scheme != identityScheme ||
		uri.Host != identityHost ||
		uri.User != nil ||
		uri.Opaque != "" ||
		uri.RawPath != "" ||
		uri.RawQuery != "" ||
		uri.ForceQuery ||
		uri.Fragment != "" ||
		uri.RawFragment != "" {
		return empty, ErrInvalidCertificateIdentity
	}

	parts := strings.Split(uri.Path, "/")

	if len(parts) != 6 ||
		parts[0] != "" ||
		parts[1] != "v1" {
		return empty, ErrInvalidCertificateIdentity
	}

	workspaceID, err := uuid.Parse(parts[2])
	if err != nil {
		return empty, ErrInvalidCertificateIdentity
	}

	targetID, err := uuid.Parse(parts[3])
	if err != nil {
		return empty, ErrInvalidCertificateIdentity
	}

	agentID, err := uuid.Parse(parts[4])
	if err != nil {
		return empty, ErrInvalidCertificateIdentity
	}

	credentialID, err := uuid.Parse(parts[5])
	if err != nil {
		return empty, ErrInvalidCertificateIdentity
	}

	identity := CertificateIdentity{
		Identity: protocol.Identity{
			WorkspaceID: workspaceID,
			TargetID:    targetID,
			AgentID:     agentID,
		},
		CredentialID: credentialID,
	}

	canonical, err := identity.URI()
	if err != nil {
		return empty, err
	}

	if canonical.String() != uri.String() {
		return empty, ErrInvalidCertificateIdentity
	}

	return identity, nil
}

// IdentityFromCertificate extracts the machine identity
// from the certificate's URI Subject Alternative Name.
//
// This function does not verify certificate trust,
// validity, proof of possession or revocation.
func IdentityFromCertificate(
	certificate *x509.Certificate,
) (CertificateIdentity, error) {
	var empty CertificateIdentity

	if certificate == nil ||
		certificate.IsCA ||
		len(certificate.URIs) != 1 ||
		len(certificate.DNSNames) != 0 ||
		len(certificate.EmailAddresses) != 0 ||
		len(certificate.IPAddresses) != 0 {
		return empty, ErrInvalidCertificateIdentity
	}

	return ParseIdentityURI(certificate.URIs[0])
}
