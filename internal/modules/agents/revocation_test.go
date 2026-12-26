package agents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func createPendingTestCredential(
	t *testing.T,
	f agentFixture,
	identity protocol.Identity,
) uuid.UUID {
	t.Helper()

	_, request := newEnrollmentRequest(t)

	credentialID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)

	issued, err := f.authority.Issue(
		request.CSR,
		agentpki.CertificateIdentity{
			Identity:     identity,
			CredentialID: credentialID,
		},
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	err = f.store.Client.AgentCredential.
		Create().
		SetID(credentialID).
		SetAgentID(identity.AgentID).
		SetState(agentcredential.StatePending).
		SetCertificateDer(issued.CertificateDER).
		SetFingerprint(issued.Fingerprint[:]).
		SetPublicKeyFingerprint(issued.PublicKeyFingerprint[:]).
		SetIssuerFingerprint(issued.IssuerFingerprint[:]).
		SetNotBefore(issued.NotBefore).
		SetExpiresAt(issued.ExpiresAt).
		SetCreatedAt(now).
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	return credentialID
}

func setTestAgentSession(
	t *testing.T,
	f agentFixture,
	agentID uuid.UUID,
) uuid.UUID {
	t.Helper()

	sessionID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)

	err := f.store.Client.Agent.
		UpdateOneID(agentID).
		SetSessionID(sessionID).
		SetProtocolVersion(int(protocol.CurrentVersion)).
		SetAgentVersion("test").
		SetSessionStartedAt(now).
		SetLastSeenAt(now).
		SetUpdatedAt(now).
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	return sessionID
}

func TestAgentRevocationAuthorization(t *testing.T) {
	f := newAgentFixture(t)

	response, connection := createAuthenticatedTestAgent(t, f)

	tests := []struct {
		name        string
		userID      uuid.UUID
		workspaceID uuid.UUID
		targetID    uuid.UUID
		agentID     uuid.UUID
		expectedErr error
	}{
		{
			"member",
			f.memberID,
			f.workspaceID,
			f.targetID,
			response.Identity.AgentID,
			ErrAccessDenied,
		},
		{
			"viewer",
			f.viewerID,
			f.workspaceID,
			f.targetID,
			response.Identity.AgentID,
			ErrAccessDenied,
		},
		{
			"outsider",
			f.outsiderID,
			f.workspaceID,
			f.targetID,
			response.Identity.AgentID,
			ErrAccessDenied,
		},
		{
			"foreign workspace",
			f.ownerID,
			f.foreignWorkspaceID,
			f.targetID,
			response.Identity.AgentID,
			ErrTargetNotFound,
		},
		{
			"foreign target",
			f.ownerID,
			f.foreignWorkspaceID,
			f.foreignTargetID,
			response.Identity.AgentID,
			ErrAgentNotFound,
		},
		{
			"unknown agent",
			f.ownerID,
			f.workspaceID,
			f.targetID,
			uuid.New(),
			ErrAgentNotFound,
		},
		{
			"missing agent",
			f.ownerID,
			f.workspaceID,
			f.targetID,
			uuid.Nil,
			ErrInvalidInput,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := f.service.RevokeAgent(
				f.ctx,
				test.userID,
				test.workspaceID,
				test.targetID,
				test.agentID,
			)

			if !errors.Is(err, test.expectedErr) {
				t.Fatalf(
					"expected %v, got %v",
					test.expectedErr,
					err,
				)
			}

			if result.Identity.AgentID != uuid.Nil {
				t.Fatal("unauthorized response contained an agent")
			}
		})
	}

	t.Log("verifying that rejected revocations changed nothing")

	err := f.service.withAuthenticatedAgent(
		f.ctx,
		connection,
		false,
		func(
			_ *ent.Client,
			_ authenticatedAgent,
		) error {
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAgentRevocationIntegration(t *testing.T) {
	f := newAgentFixture(t)

	response, connection := createAuthenticatedTestAgent(t, f)

	pendingID := createPendingTestCredential(
		t,
		f,
		response.Identity,
	)

	setTestAgentSession(t, f, response.Identity.AgentID)

	t.Log("revoking agent and all credentials as admin")

	result, err := f.service.RevokeAgent(
		f.ctx,
		f.adminID,
		f.workspaceID,
		f.targetID,
		response.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.RevokedAt == nil {
		t.Fatal("agent was not revoked")
	}

	if result.ProtocolVersion != nil ||
		result.SessionStartedAt != nil {
		t.Fatal("agent session was not cleared")
	}

	record, err := f.store.Client.Agent.Get(
		f.ctx,
		response.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.SessionID != nil ||
		record.ProtocolVersion != nil ||
		record.SessionStartedAt != nil ||
		record.RevokedAt == nil {
		t.Fatal("unexpected persisted agent state")
	}

	if record.LastSeenAt == nil {
		t.Fatal("historical last seen timestamp was removed")
	}

	for _, id := range []uuid.UUID{
		response.Credential.ID,
		pendingID,
	} {
		credential, err := f.store.Client.AgentCredential.Get(
			f.ctx,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		if credential.State != agentcredential.StateRevoked ||
			credential.RevokedAt == nil {
			t.Fatal("credential was not revoked")
		}

		if !credential.RevokedAt.Equal(*result.RevokedAt) {
			t.Fatal("unexpected credential revocation timestamp")
		}
	}

	requireAgentAuthenticationRejected(
		t,
		f,
		connection,
		false,
		ErrAgentRevoked,
	)

	events, err := f.store.Client.AuditEvent.Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ActionIn(
				string(audit.ActionAgentRevoked),
				string(audit.ActionAgentCredentialRevoked),
			),
		).
		All(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(events) != 3 {
		t.Fatalf("expected 3 audit events, got %d", len(events))
	}

	var requestID uuid.UUID

	resourceIDs := make(map[uuid.UUID]bool)

	for _, event := range events {
		if event.ActorType != auditevent.ActorTypeUser ||
			event.ActorID == nil ||
			*event.ActorID != f.adminID ||
			event.Outcome != auditevent.OutcomeSuccess ||
			event.RequestID == nil ||
			*event.RequestID == uuid.Nil ||
			event.ResourceID == nil {
			t.Fatal("unexpected revocation audit event")
		}

		if requestID == uuid.Nil {
			requestID = *event.RequestID
		}

		if *event.RequestID != requestID {
			t.Fatal("revocation audit events are not correlated")
		}

		resourceIDs[*event.ResourceID] = true
	}

	for _, id := range []uuid.UUID{
		response.Identity.AgentID,
		response.Credential.ID,
		pendingID,
	} {
		if !resourceIDs[id] {
			t.Fatal("missing resource audit event")
		}
	}

	t.Log("creating a replacement enrollment token")

	replacement := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	t.Log("verifying idempotent revocation")

	repeated, err := f.service.RevokeAgent(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		response.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if repeated.RevokedAt == nil ||
		!repeated.RevokedAt.Equal(*result.RevokedAt) {
		t.Fatal("repeated revocation changed the timestamp")
	}

	count, err := f.store.Client.AuditEvent.Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ActionIn(
				string(audit.ActionAgentRevoked),
				string(audit.ActionAgentCredentialRevoked),
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 3 {
		t.Fatal("repeated revocation created new audit events")
	}

	token, err := f.store.Client.AgentEnrollmentToken.Get(
		f.ctx,
		replacement.Metadata.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if token.RevokedAt != nil || token.ConsumedAt != nil {
		t.Fatal("replacement enrollment token was invalidated")
	}

	t.Log("enrolling and authenticating the replacement agent")

	privateKey, request := newEnrollmentRequest(t)

	enrolled, err := f.service.Enroll(
		f.ctx,
		replacement.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if enrolled.Identity.AgentID == response.Identity.AgentID {
		t.Fatal("replacement reused revoked agent identity")
	}

	replacementConnection := testAgentTLSConnection(
		t,
		f,
		privateKey,
		enrolled.Credential,
	)

	err = f.service.withAuthenticatedAgent(
		f.ctx,
		replacementConnection,
		false,
		func(
			_ *ent.Client,
			auth authenticatedAgent,
		) error {
			if auth.agent.ID != enrolled.Identity.AgentID {
				t.Fatal("unexpected replacement agent")
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	requireAgentAuthenticationRejected(
		t,
		f,
		connection,
		false,
		ErrAgentRevoked,
	)
}

func TestAgentRevocationAuditRollback(t *testing.T) {
	f := newAgentFixture(t)

	response, connection := createAuthenticatedTestAgent(t, f)

	pendingID := createPendingTestCredential(
		t,
		f,
		response.Identity,
	)

	sessionID := setTestAgentSession(
		t,
		f,
		response.Identity.AgentID,
	)

	injectedErr := errors.New("injected audit failure")
	failAudit := true
	failures := 0

	f.store.Client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(
					ctx context.Context,
					mutation ent.Mutation,
				) (ent.Value, error) {
					event, ok := mutation.(*ent.AuditEventMutation)

					if ok && event.Op() == ent.OpCreate {
						action, exists := event.Action()

						if exists &&
							failAudit &&
							action == string(audit.ActionAgentRevoked) {
							failures++
							return nil, injectedErr
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("injecting failure after credential revocation")

	result, err := f.service.RevokeAgent(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		response.Identity.AgentID,
	)

	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unexpected error: %v", err)
	}

	if failures != 1 {
		t.Fatal("expected exactly one injected failure")
	}

	if result.Identity.AgentID != uuid.Nil {
		t.Fatal("failed revocation returned an agent")
	}

	record, err := f.store.Client.Agent.Get(
		f.ctx,
		response.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.RevokedAt != nil ||
		record.SessionID == nil ||
		*record.SessionID != sessionID {
		t.Fatal("agent revocation was not rolled back")
	}

	active, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		response.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if active.State != agentcredential.StateActive ||
		active.RevokedAt != nil {
		t.Fatal("active credential revocation was not rolled back")
	}

	pending, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		pendingID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if pending.State != agentcredential.StatePending ||
		pending.RevokedAt != nil {
		t.Fatal("pending credential revocation was not rolled back")
	}

	count, err := f.store.Client.AuditEvent.Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ActionIn(
				string(audit.ActionAgentRevoked),
				string(audit.ActionAgentCredentialRevoked),
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatal("revocation audit events were not rolled back")
	}

	err = f.service.withAuthenticatedAgent(
		f.ctx,
		connection,
		false,
		func(
			_ *ent.Client,
			_ authenticatedAgent,
		) error {
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("retrying revocation after rollback")

	failAudit = false

	result, err = f.service.RevokeAgent(
		f.ctx,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		response.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.RevokedAt == nil {
		t.Fatal("retry did not revoke agent")
	}

	requireAgentAuthenticationRejected(
		t,
		f,
		connection,
		false,
		ErrAgentRevoked,
	)
}
