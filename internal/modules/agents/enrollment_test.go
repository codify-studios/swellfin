package agents

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentenrollmenttoken"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func newEnrollmentRequest(
	t *testing.T,
) (ed25519.PrivateKey, protocol.EnrollmentRequest) {
	t.Helper()

	privateKey, csr, err := agentpki.GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		clear(privateKey)
	})

	return privateKey, protocol.EnrollmentRequest{
		SupportedVersions: protocol.SupportedVersions(),
		CSR:               csr,
	}
}

func createTestEnrollmentToken(
	t *testing.T,
	f agentFixture,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	ttl time.Duration,
) CreateEnrollmentTokenResult {
	t.Helper()

	result, err := f.service.CreateEnrollmentToken(
		f.ctx,
		userID,
		workspaceID,
		targetID,
		ttl,
	)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func TestAgentEnrollmentIntegration(t *testing.T) {
	f := newAgentFixture(t)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	privateKey, request := newEnrollmentRequest(t)

	t.Log("enrolling agent with a valid token and CSR")

	response, err := f.service.Enroll(
		f.ctx,
		token.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := response.Validate(); err != nil {
		t.Fatal(err)
	}

	if response.Version != protocol.CurrentVersion ||
		response.Identity.WorkspaceID != f.workspaceID ||
		response.Identity.TargetID != f.targetID ||
		response.Identity.AgentID == uuid.Nil {
		t.Fatal("unexpected enrollment identity")
	}

	t.Log("verifying issued client certificate")

	if len(response.Credential.CertificateChain) != 2 {
		t.Fatal("unexpected certificate chain length")
	}

	certificate, err := x509.ParseCertificate(
		response.Credential.CertificateChain[0],
	)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(
		response.Credential.CertificateChain[1],
		f.authority.CertificateDER(),
	) {
		t.Fatal("unexpected issuing CA")
	}

	_, err = certificate.Verify(x509.VerifyOptions{
		Roots:       f.authority.ClientCAPool(),
		CurrentTime: time.Now().UTC(),
		KeyUsages: []x509.ExtKeyUsage{
			x509.ExtKeyUsageClientAuth,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	certificateIdentity, err := agentpki.IdentityFromCertificate(
		certificate,
	)
	if err != nil {
		t.Fatal(err)
	}

	if certificateIdentity.Identity != response.Identity ||
		certificateIdentity.CredentialID != response.Credential.ID {
		t.Fatal("certificate identity does not match enrollment")
	}

	publicKey, ok := certificate.PublicKey.(ed25519.PublicKey)

	if !ok {
		t.Fatal("unexpected public key algorithm")
	}

	if !publicKey.Equal(privateKey.Public()) {
		t.Fatal("certificate public key does not match agent key")
	}

	t.Log("verifying persisted agent and credential")

	record, err := f.store.Client.Agent.Get(
		f.ctx,
		response.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.TargetID != f.targetID ||
		record.RevokedAt != nil ||
		record.SessionID != nil ||
		record.ProtocolVersion != nil {
		t.Fatal("unexpected initial agent state")
	}

	credential, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		response.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if credential.AgentID != record.ID ||
		credential.State != agentcredential.StateActive ||
		credential.ActivatedAt == nil ||
		credential.RevokedAt != nil {
		t.Fatal("unexpected initial credential state")
	}

	if !bytes.Equal(
		credential.CertificateDer,
		certificate.Raw,
	) {
		t.Fatal("persisted certificate does not match")
	}

	fingerprint := sha256.Sum256(certificate.Raw)

	if !bytes.Equal(
		credential.Fingerprint,
		fingerprint[:],
	) {
		t.Fatal("unexpected certificate fingerprint")
	}

	keyFingerprint := sha256.Sum256(
		certificate.RawSubjectPublicKeyInfo,
	)

	if !bytes.Equal(
		credential.PublicKeyFingerprint,
		keyFingerprint[:],
	) {
		t.Fatal("unexpected public key fingerprint")
	}

	issuerFingerprint := sha256.Sum256(
		f.authority.CertificateDER(),
	)

	if !bytes.Equal(
		credential.IssuerFingerprint,
		issuerFingerprint[:],
	) {
		t.Fatal("unexpected issuer fingerprint")
	}

	if !credential.ExpiresAt.Equal(
		response.Credential.ExpiresAt,
	) || !certificate.NotAfter.Equal(
		credential.ExpiresAt,
	) {
		t.Fatal("credential expiration does not match")
	}

	t.Log("verifying token consumption")

	consumed, err := f.store.Client.AgentEnrollmentToken.Get(
		f.ctx,
		token.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if consumed.ConsumedAt == nil ||
		consumed.RevokedAt != nil {
		t.Fatal("enrollment token was not consumed")
	}

	t.Log("verifying committed enrollment audit events")

	expectedEvents := []struct {
		action       audit.Action
		resourceType audit.ResourceType
		resourceID   uuid.UUID
	}{
		{
			audit.ActionAgentEnrollmentTokenConsumed,
			audit.ResourceAgentEnrollmentToken,
			token.Metadata.ID,
		},
		{
			audit.ActionAgentEnrolled,
			audit.ResourceAgent,
			response.Identity.AgentID,
		},
		{
			audit.ActionAgentCredentialIssued,
			audit.ResourceAgentCredential,
			response.Credential.ID,
		},
		{
			audit.ActionAgentCredentialActivated,
			audit.ResourceAgentCredential,
			response.Credential.ID,
		},
	}

	var requestID uuid.UUID

	for _, expected := range expectedEvents {
		event, err := f.store.Client.AuditEvent.
			Query().
			Where(
				auditevent.WorkspaceIDEQ(f.workspaceID),
				auditevent.ActionEQ(string(expected.action)),
				auditevent.ResourceTypeEQ(
					string(expected.resourceType),
				),
				auditevent.ResourceIDEQ(expected.resourceID),
			).
			Only(f.ctx)
		if err != nil {
			t.Fatal(err)
		}

		if event.ActorType != auditevent.ActorTypeSystem ||
			event.ActorID != nil ||
			event.RequestID == nil ||
			*event.RequestID == uuid.Nil {
			t.Fatal("unexpected enrollment audit event")
		}

		if requestID == uuid.Nil {
			requestID = *event.RequestID
		}

		if *event.RequestID != requestID {
			t.Fatal("different enrollment request IDs")
		}
	}

	t.Log("rejecting enrollment token replay")

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)
}

func TestAgentEnrollmentRejections(t *testing.T) {
	f := newAgentFixture(t)

	_, request := newEnrollmentRequest(t)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	t.Log("rejecting malformed and unknown enrollment tokens")

	requireRejectedEnrollment(
		t,
		f,
		"invalid-token",
		request,
		ErrInvalidEnrollmentToken,
	)

	unknownToken, _ := security.GenerateEnrollmentToken()

	requireRejectedEnrollment(
		t,
		f,
		unknownToken.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	t.Log("rejecting unsupported protocol version")

	invalidVersion := request
	invalidVersion.SupportedVersions = []protocol.Version{65535}

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		invalidVersion,
		ErrInvalidInput,
	)

	t.Log("rejecting malformed CSR")

	invalidCSR := request
	invalidCSR.CSR = []byte("malformed certificate request")

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		invalidCSR,
		ErrInvalidCredential,
	)

	t.Log("rejecting revoked enrollment token")

	_, err := f.service.RevokeEnrollmentToken(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		token.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	requireRejectedEnrollment(
		t,
		f,
		token.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	t.Log("rejecting expired enrollment token")

	expiring := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		time.Minute,
	)

	f.service.now = func() time.Time {
		return expiring.Metadata.ExpiresAt
	}

	requireRejectedEnrollment(
		t,
		f,
		expiring.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	f.service.now = time.Now

	t.Log("rejecting enrollment after issuer role downgrade")

	adminToken := createTestEnrollmentToken(
		t,
		f,
		f.adminID,
		f.workspaceID,
		f.targetID,
		0,
	)

	_, err = f.store.Client.WorkspaceMembership.
		Update().
		Where(
			workspacemembership.UserIDEQ(f.adminID),
			workspacemembership.WorkspaceIDEQ(f.workspaceID),
		).
		SetRole(workspacemembership.RoleMember).
		Save(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	requireRejectedEnrollment(
		t,
		f,
		adminToken.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	t.Log("rejecting enrollment for an archived target")

	archivedToken := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	err = f.store.Client.DeploymentTarget.
		UpdateOneID(f.targetID).
		SetArchivedAt(time.Now().UTC()).
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	requireRejectedEnrollment(
		t,
		f,
		archivedToken.Token.Reveal(),
		request,
		ErrInvalidEnrollmentToken,
	)

	t.Log("verifying rejected enrollments persisted no agent")

	count, err := f.store.Client.Agent.
		Query().
		Where(agent.TargetIDEQ(f.targetID)).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatal("rejected enrollment persisted an agent")
	}

	count, err = f.store.Client.AgentEnrollmentToken.
		Query().
		Where(
			agentenrollmenttoken.TargetIDEQ(f.targetID),
			agentenrollmenttoken.ConsumedAtNotNil(),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatal("rejected enrollment consumed a token")
	}

	requireTokenAuditCount(
		t,
		f,
		audit.ActionAgentEnrollmentTokenConsumed,
		0,
	)
}

func TestAgentEnrollmentPublicKeyReuse(t *testing.T) {
	f := newAgentFixture(t)

	_, request := newEnrollmentRequest(t)

	first := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		0,
	)

	_, err := f.service.Enroll(
		f.ctx,
		first.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	second := createTestEnrollmentToken(
		t,
		f,
		f.outsiderID,
		f.foreignWorkspaceID,
		f.foreignTargetID,
		0,
	)

	t.Log("rejecting public key reuse across workspaces")

	requireRejectedEnrollment(
		t,
		f,
		second.Token.Reveal(),
		request,
		ErrInvalidCredential,
	)

	t.Log("enrolling independent agent with a fresh key")

	_, freshRequest := newEnrollmentRequest(t)

	response, err := f.service.Enroll(
		f.ctx,
		second.Token.Reveal(),
		freshRequest,
	)
	if err != nil {
		t.Fatal(err)
	}

	if response.Identity.WorkspaceID != f.foreignWorkspaceID ||
		response.Identity.TargetID != f.foreignTargetID {
		t.Fatal("agent identity escaped target scope")
	}
}

func requireRejectedEnrollment(
	t *testing.T,
	f agentFixture,
	rawToken string,
	request protocol.EnrollmentRequest,
	expectedErr error,
) {
	t.Helper()

	response, err := f.service.Enroll(
		f.ctx,
		rawToken,
		request,
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected %v, got %v",
			expectedErr,
			err,
		)
	}

	if response.Identity.AgentID != uuid.Nil ||
		response.Credential.ID != uuid.Nil ||
		len(response.Credential.CertificateChain) != 0 {
		t.Fatal("rejected enrollment returned credentials")
	}
}
