package agents

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func requireRotationRejected(
	t *testing.T,
	f agentFixture,
	connection *tls.ConnectionState,
	request protocol.RotateCredentialRequest,
	expectedErr error,
) {
	t.Helper()

	response, err := f.service.RotateCredential(
		f.ctx,
		connection,
		request,
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected %v, got %v",
			expectedErr,
			err,
		)
	}

	if response.Credential.ID != uuid.Nil ||
		len(response.Credential.CertificateChain) != 0 {
		t.Fatal("rejected rotation returned a credential")
	}
}

func TestAgentRotationIntegration(t *testing.T) {
	f := newAgentFixture(t)

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	oldKey, enrollmentRequest := newEnrollmentRequest(t)

	enrollment, err := f.service.Enroll(
		f.ctx,
		token.Token.Reveal(),
		enrollmentRequest,
	)
	if err != nil {
		t.Fatal(err)
	}

	activeConnection := testAgentTLSConnection(
		t,
		f,
		oldKey,
		enrollment.Credential,
	)

	first := helloTestAgent(t, f, activeConnection)

	newKey, nextRequest := newEnrollmentRequest(t)

	request := protocol.RotateCredentialRequest{
		Session: testSessionRef(first),
		CSR:     nextRequest.CSR,
	}

	t.Log("rejecting invalid rotation session")

	invalidSession := request
	invalidSession.Session.SessionID = uuid.New()

	requireRotationRejected(
		t,
		f,
		activeConnection,
		invalidSession,
		ErrInvalidSession,
	)

	t.Log("rejecting reuse of active public key")

	reusedKey := request
	reusedKey.CSR = enrollmentRequest.CSR

	requireRotationRejected(
		t,
		f,
		activeConnection,
		reusedKey,
		ErrInvalidCredential,
	)

	t.Log("rejecting malformed CSR")

	invalidCSR := request
	invalidCSR.CSR = []byte("invalid CSR")

	requireRotationRejected(
		t,
		f,
		activeConnection,
		invalidCSR,
		ErrInvalidCredential,
	)

	t.Log("issuing pending replacement credential")

	rotated, err := f.service.RotateCredential(
		f.ctx,
		activeConnection,
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if rotated.Credential.ID == uuid.Nil ||
		rotated.Credential.ID == enrollment.Credential.ID {
		t.Fatal("unexpected replacement credential ID")
	}

	pending, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		rotated.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if pending.AgentID != enrollment.Identity.AgentID ||
		pending.State != agentcredential.StatePending ||
		pending.ActivatedAt != nil ||
		pending.RevokedAt != nil {
		t.Fatal("unexpected pending credential state")
	}

	previous, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		enrollment.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if previous.State != agentcredential.StateActive ||
		previous.RevokedAt != nil {
		t.Fatal("previous credential was revoked too early")
	}

	t.Log("verifying existing session remains usable")

	_, err = f.service.Heartbeat(
		f.ctx,
		activeConnection,
		protocol.HeartbeatRequest{
			Session: testSessionRef(first),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("retrying rotation after reconnect")

	reconnected := helloTestAgent(t, f, activeConnection)

	request.Session = testSessionRef(reconnected)

	repeated, err := f.service.RotateCredential(
		f.ctx,
		activeConnection,
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if repeated.Credential.ID != rotated.Credential.ID ||
		!repeated.Credential.ExpiresAt.Equal(
			rotated.Credential.ExpiresAt,
		) {
		t.Fatal("rotation retry returned a different credential")
	}

	if len(repeated.Credential.CertificateChain) !=
		len(rotated.Credential.CertificateChain) {
		t.Fatal("rotation retry changed certificate chain")
	}

	for i := range rotated.Credential.CertificateChain {
		if !bytes.Equal(
			rotated.Credential.CertificateChain[i],
			repeated.Credential.CertificateChain[i],
		) {
			t.Fatal("rotation retry changed certificate bytes")
		}
	}

	t.Log("rejecting another rotation while pending")

	_, competingRequest := newEnrollmentRequest(t)

	requireRotationRejected(
		t,
		f,
		activeConnection,
		protocol.RotateCredentialRequest{
			Session: request.Session,
			CSR:     competingRequest.CSR,
		},
		ErrCredentialRotationPending,
	)

	count, err := f.store.Client.AgentCredential.
		Query().
		Where(
			agentcredential.AgentIDEQ(
				enrollment.Identity.AgentID,
			),
			agentcredential.StateEQ(agentcredential.StatePending),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected one pending credential, got %d", count)
	}

	auditCount, err := f.store.Client.AuditEvent.
		Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ResourceIDEQ(rotated.Credential.ID),
			auditevent.ActionEQ(
				string(audit.ActionAgentCredentialIssued),
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if auditCount != 1 {
		t.Fatal("rotation issued duplicate audit events")
	}

	t.Log("authenticating with replacement certificate")

	replacementConnection := testAgentTLSConnection(
		t,
		f,
		newKey,
		rotated.Credential,
	)

	requireHeartbeatRejected(
		t,
		f,
		replacementConnection,
		request.Session,
		ErrInvalidCredential,
	)

	t.Log("activating rotated credential")

	activated := helloTestAgent(t, f, replacementConnection)

	if activated.Identity != enrollment.Identity ||
		activated.SessionID == reconnected.SessionID {
		t.Fatal("unexpected rotated session")
	}

	previous, err = f.store.Client.AgentCredential.Get(
		f.ctx,
		enrollment.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if previous.State != agentcredential.StateRevoked ||
		previous.RevokedAt == nil {
		t.Fatal("old credential was not revoked")
	}

	current, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		rotated.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.State != agentcredential.StateActive ||
		current.ActivatedAt == nil {
		t.Fatal("replacement credential was not activated")
	}

	requireRotationRejected(
		t,
		f,
		activeConnection,
		request,
		ErrInvalidCredential,
	)

	_, err = f.service.Heartbeat(
		f.ctx,
		replacementConnection,
		protocol.HeartbeatRequest{
			Session: testSessionRef(activated),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("rejecting reuse of historical revoked key")

	requireRotationRejected(
		t,
		f,
		replacementConnection,
		protocol.RotateCredentialRequest{
			Session: testSessionRef(activated),
			CSR:     enrollmentRequest.CSR,
		},
		ErrInvalidCredential,
	)
}

func TestAgentRotationPublicKeyIsolation(t *testing.T) {
	f := newAgentFixture(t)

	_, connection := createAuthenticatedTestAgent(t, f)

	session := helloTestAgent(t, f, connection)

	token := createTestEnrollmentToken(
		t,
		f,
		f.outsiderID,
		f.foreignWorkspaceID,
		f.foreignTargetID,
		DefaultEnrollmentTokenTTL,
	)

	_, foreignRequest := newEnrollmentRequest(t)

	_, err := f.service.Enroll(
		f.ctx,
		token.Token.Reveal(),
		foreignRequest,
	)
	if err != nil {
		t.Fatal(err)
	}

	requireRotationRejected(
		t,
		f,
		connection,
		protocol.RotateCredentialRequest{
			Session: testSessionRef(session),
			CSR:     foreignRequest.CSR,
		},
		ErrInvalidCredential,
	)
}

func TestAgentRotationConcurrent(t *testing.T) {
	f := newAgentFixture(t)

	enrollment, connection := createAuthenticatedTestAgent(t, f)

	session := helloTestAgent(t, f, connection)

	_, first := newEnrollmentRequest(t)
	_, second := newEnrollmentRequest(t)

	requests := []protocol.RotateCredentialRequest{
		{
			Session: testSessionRef(session),
			CSR:     first.CSR,
		},
		{
			Session: testSessionRef(session),
			CSR:     second.CSR,
		},
	}

	const workers = 8

	type rotationResult struct {
		response protocol.RotateCredentialResponse
		err      error
	}

	results := make(chan rotationResult, workers)
	start := make(chan struct{})

	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		request := requests[i%len(requests)]

		wg.Add(1)

		go func(request protocol.RotateCredentialRequest) {
			defer wg.Done()

			<-start

			response, err := f.service.RotateCredential(
				f.ctx,
				connection,
				request,
			)

			results <- rotationResult{
				response: response,
				err:      err,
			}
		}(request)
	}

	close(start)

	wg.Wait()
	close(results)

	var credentialID uuid.UUID

	var succeeded int
	var rejected int

	for result := range results {
		switch {
		case result.err == nil:
			succeeded++

			if result.response.Credential.ID == uuid.Nil {
				t.Fatal("rotation returned empty credential ID")
			}

			if credentialID == uuid.Nil {
				credentialID = result.response.Credential.ID
			}

			if result.response.Credential.ID != credentialID {
				t.Fatal("concurrent rotation issued multiple credentials")
			}

		case errors.Is(
			result.err,
			ErrCredentialRotationPending,
		):
			rejected++

		default:
			t.Fatalf("unexpected rotation error: %v", result.err)
		}
	}

	if succeeded != workers/2 || rejected != workers/2 {
		t.Fatalf(
			"unexpected rotation results: %d successful, %d rejected",
			succeeded,
			rejected,
		)
	}

	count, err := f.store.Client.AgentCredential.
		Query().
		Where(
			agentcredential.AgentIDEQ(
				enrollment.Identity.AgentID,
			),
			agentcredential.StateEQ(agentcredential.StatePending),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected one pending credential, got %d", count)
	}

	auditCount, err := f.store.Client.AuditEvent.
		Query().
		Where(
			auditevent.WorkspaceIDEQ(f.workspaceID),
			auditevent.ResourceIDEQ(credentialID),
			auditevent.ActionEQ(
				string(audit.ActionAgentCredentialIssued),
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if auditCount != 1 {
		t.Fatal("concurrent rotation produced duplicate audit events")
	}
}

func TestAgentRotationAuditRollback(t *testing.T) {
	f := newAgentFixture(t)

	enrollment, connection := createAuthenticatedTestAgent(t, f)

	session := helloTestAgent(t, f, connection)

	_, nextRequest := newEnrollmentRequest(t)

	request := protocol.RotateCredentialRequest{
		Session: testSessionRef(session),
		CSR:     nextRequest.CSR,
	}

	injectedErr := errors.New("injected rotation audit failure")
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
							action == string(audit.ActionAgentCredentialIssued) {
							failures++
							return nil, injectedErr
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("injecting failure after storing pending credential")

	requireRotationRejected(
		t,
		f,
		connection,
		request,
		ErrUnavailable,
	)

	if failures != 1 {
		t.Fatal("expected exactly one injected audit failure")
	}

	count, err := f.store.Client.AgentCredential.
		Query().
		Where(
			agentcredential.AgentIDEQ(
				enrollment.Identity.AgentID,
			),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatal("pending credential was not rolled back")
	}

	active, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		enrollment.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if active.State != agentcredential.StateActive ||
		active.RevokedAt != nil {
		t.Fatal("existing credential state changed")
	}

	t.Log("retrying rotation with the same CSR")

	failAudit = false

	response, err := f.service.RotateCredential(
		f.ctx,
		connection,
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	if response.Credential.ID == uuid.Nil {
		t.Fatal("rotation retry returned no credential")
	}
}
