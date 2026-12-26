package agents

import (
	"context"
	"crypto/tls"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func helloTestAgent(
	t *testing.T,
	f agentFixture,
	connection *tls.ConnectionState,
) protocol.HelloResponse {
	t.Helper()

	response, err := f.service.Hello(
		f.ctx,
		connection,
		protocol.HelloRequest{
			SupportedVersions: protocol.SupportedVersions(),
			AgentVersion:      "test",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return response
}

func testSessionRef(
	response protocol.HelloResponse,
) protocol.SessionRef {
	return protocol.SessionRef{
		Version:   response.Version,
		SessionID: response.SessionID,
	}
}

func createTestPendingConnection(
	t *testing.T,
	f agentFixture,
	identity protocol.Identity,
) (uuid.UUID, *tls.ConnectionState) {
	t.Helper()

	privateKey, request := newEnrollmentRequest(t)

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

	connection := testAgentTLSConnection(
		t,
		f,
		privateKey,
		protocol.Credential{
			ID: credentialID,
			CertificateChain: [][]byte{
				issued.CertificateDER,
				f.authority.CertificateDER(),
			},
			ExpiresAt: issued.ExpiresAt,
		},
	)

	return credentialID, connection
}

func requireHeartbeatRejected(
	t *testing.T,
	f agentFixture,
	connection *tls.ConnectionState,
	session protocol.SessionRef,
	expectedErr error,
) {
	t.Helper()

	response, err := f.service.Heartbeat(
		f.ctx,
		connection,
		protocol.HeartbeatRequest{
			Session: session,
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected %v, got %v",
			expectedErr,
			err,
		)
	}

	if !response.ServerTime.IsZero() {
		t.Fatal("rejected heartbeat returned server time")
	}
}

func TestAgentSessionLifecycle(t *testing.T) {
	f := newAgentFixture(t)

	enrollment, connection := createAuthenticatedTestAgent(t, f)

	now := time.Now().UTC().Truncate(time.Microsecond)

	f.service.now = func() time.Time {
		return now
	}

	t.Log("rejecting heartbeat before session establishment")

	requireHeartbeatRejected(
		t,
		f,
		connection,
		protocol.SessionRef{
			Version:   protocol.CurrentVersion,
			SessionID: uuid.New(),
		},
		ErrInvalidSession,
	)

	t.Log("establishing agent session")

	first := helloTestAgent(t, f, connection)

	if first.SessionID == uuid.Nil ||
		first.Version != protocol.CurrentVersion ||
		first.Identity != enrollment.Identity {
		t.Fatal("unexpected hello response")
	}

	if first.HeartbeatIntervalSeconds != int(
		protocol.HeartbeatInterval.Seconds(),
	) {
		t.Fatal("unexpected heartbeat interval")
	}

	if first.Transport.TLSVersion != tls.VersionTLS13 ||
		first.Transport.KeyExchangeGroup != uint16(connection.CurveID) {
		t.Fatal("unexpected negotiated transport")
	}

	record, err := f.store.Client.Agent.Get(
		f.ctx,
		enrollment.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.SessionID == nil ||
		*record.SessionID != first.SessionID ||
		record.ProtocolVersion == nil ||
		*record.ProtocolVersion != int(first.Version) ||
		record.AgentVersion != "test" ||
		record.SessionStartedAt == nil ||
		!record.SessionStartedAt.Equal(now) ||
		record.LastSeenAt == nil ||
		!record.LastSeenAt.Equal(now) {
		t.Fatal("unexpected persisted session state")
	}

	t.Log("updating heartbeat timestamp")

	now = now.Add(protocol.HeartbeatInterval)

	heartbeat, err := f.service.Heartbeat(
		f.ctx,
		connection,
		protocol.HeartbeatRequest{
			Session: testSessionRef(first),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if !heartbeat.ServerTime.Equal(now) {
		t.Fatal("unexpected heartbeat server time")
	}

	record, err = f.store.Client.Agent.Get(
		f.ctx,
		enrollment.Identity.AgentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if record.LastSeenAt == nil ||
		!record.LastSeenAt.Equal(now) {
		t.Fatal("last seen timestamp was not updated")
	}

	t.Log("reconnecting agent")

	second := helloTestAgent(t, f, connection)

	if second.SessionID == first.SessionID {
		t.Fatal("reconnect reused previous session")
	}

	requireHeartbeatRejected(
		t,
		f,
		connection,
		testSessionRef(first),
		ErrInvalidSession,
	)

	t.Log("rejecting unknown session identifiers")

	requireHeartbeatRejected(
		t,
		f,
		connection,
		protocol.SessionRef{
			Version:   protocol.CurrentVersion,
			SessionID: uuid.New(),
		},
		ErrInvalidSession,
	)

	t.Log("rejecting expired session at timeout boundary")

	now = now.Add(SessionIdleTimeout)

	requireHeartbeatRejected(
		t,
		f,
		connection,
		testSessionRef(second),
		ErrInvalidSession,
	)

	t.Log("reconnecting after session expiration")

	third := helloTestAgent(t, f, connection)

	if third.SessionID == second.SessionID {
		t.Fatal("expired session was reused")
	}

	_, err = f.service.Heartbeat(
		f.ctx,
		connection,
		protocol.HeartbeatRequest{
			Session: testSessionRef(third),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAgentSessionIsolation(t *testing.T) {
	f := newAgentFixture(t)

	_, firstConnection := createAuthenticatedTestAgent(t, f)

	first := helloTestAgent(t, f, firstConnection)

	token := createTestEnrollmentToken(
		t,
		f,
		f.outsiderID,
		f.foreignWorkspaceID,
		f.foreignTargetID,
		DefaultEnrollmentTokenTTL,
	)

	privateKey, request := newEnrollmentRequest(t)

	enrolled, err := f.service.Enroll(
		f.ctx,
		token.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	secondConnection := testAgentTLSConnection(
		t,
		f,
		privateKey,
		enrolled.Credential,
	)

	second := helloTestAgent(t, f, secondConnection)

	t.Log("rejecting session from another workspace")

	requireHeartbeatRejected(
		t,
		f,
		firstConnection,
		testSessionRef(second),
		ErrInvalidSession,
	)

	requireHeartbeatRejected(
		t,
		f,
		secondConnection,
		testSessionRef(first),
		ErrInvalidSession,
	)
}

func TestAgentSessionCredentialActivation(t *testing.T) {
	f := newAgentFixture(t)

	enrollment, activeConnection := createAuthenticatedTestAgent(t, f)

	first := helloTestAgent(t, f, activeConnection)

	pendingID, pendingConnection := createTestPendingConnection(
		t,
		f,
		enrollment.Identity,
	)

	t.Log("rejecting regular operations with pending credentials")

	requireHeartbeatRejected(
		t,
		f,
		pendingConnection,
		testSessionRef(first),
		ErrInvalidCredential,
	)

	t.Log("activating pending credential through hello")

	second := helloTestAgent(t, f, pendingConnection)

	if second.SessionID == first.SessionID ||
		second.Identity != first.Identity {
		t.Fatal("unexpected activated session identity")
	}

	previous, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		enrollment.Credential.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if previous.State != agentcredential.StateRevoked ||
		previous.RevokedAt == nil {
		t.Fatal("previous credential was not revoked")
	}

	current, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		pendingID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if current.State != agentcredential.StateActive ||
		current.ActivatedAt == nil ||
		current.RevokedAt != nil {
		t.Fatal("pending credential was not activated")
	}

	if !previous.RevokedAt.Equal(*current.ActivatedAt) {
		t.Fatal("credential transition was not synchronized")
	}

	t.Log("rejecting previous credential and session")

	requireHeartbeatRejected(
		t,
		f,
		activeConnection,
		testSessionRef(first),
		ErrInvalidCredential,
	)

	requireHeartbeatRejected(
		t,
		f,
		pendingConnection,
		testSessionRef(first),
		ErrInvalidSession,
	)

	t.Log("accepting replacement credential and new session")

	_, err = f.service.Heartbeat(
		f.ctx,
		pendingConnection,
		protocol.HeartbeatRequest{
			Session: testSessionRef(second),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("rejecting reconnect with revoked credential")

	_, err = f.service.Hello(
		f.ctx,
		activeConnection,
		protocol.HelloRequest{
			SupportedVersions: protocol.SupportedVersions(),
			AgentVersion:      "test",
		},
	)

	if !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("unexpected hello error: %v", err)
	}
}

func TestAgentSessionActivationRollback(t *testing.T) {
	f := newAgentFixture(t)

	enrollment, activeConnection := createAuthenticatedTestAgent(t, f)

	first := helloTestAgent(t, f, activeConnection)

	pendingID, pendingConnection := createTestPendingConnection(
		t,
		f,
		enrollment.Identity,
	)

	injectedErr := errors.New("injected activation audit failure")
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
							action == string(audit.ActionAgentCredentialActivated) {
							failures++
							return nil, injectedErr
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("injecting credential activation audit failure")

	result, err := f.service.Hello(
		f.ctx,
		pendingConnection,
		protocol.HelloRequest{
			SupportedVersions: protocol.SupportedVersions(),
			AgentVersion:      "test",
		},
	)

	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unexpected activation error: %v", err)
	}

	if failures != 1 || result.SessionID != uuid.Nil {
		t.Fatal("unexpected failed activation response")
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
		t.Fatal("previous credential was not restored")
	}

	pending, err := f.store.Client.AgentCredential.Get(
		f.ctx,
		pendingID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if pending.State != agentcredential.StatePending ||
		pending.ActivatedAt != nil {
		t.Fatal("pending credential activation was not rolled back")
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

	t.Log("retrying pending credential activation")

	failAudit = false

	second := helloTestAgent(t, f, pendingConnection)

	if second.SessionID == first.SessionID {
		t.Fatal("successful activation reused previous session")
	}
}

func TestAgentTransportInfo(t *testing.T) {
	tests := []struct {
		name   string
		group  tls.CurveID
		hybrid bool
	}{
		{"X25519", tls.X25519, false},
		{"P-256", tls.CurveP256, false},
		{"X25519 ML-KEM", tls.X25519MLKEM768, true},
		{"P-256 ML-KEM", tls.SecP256r1MLKEM768, true},
		{"P-384 ML-KEM", tls.SecP384r1MLKEM1024, true},
		{"ML-KEM only", tls.MLKEM1024, false},
		{"unknown group", tls.CurveID(65535), false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := transportInfo(
				&tls.ConnectionState{
					Version: tls.VersionTLS13,
					CurveID: test.group,
				},
			)

			if result.TLSVersion != tls.VersionTLS13 ||
				result.KeyExchangeGroup != uint16(test.group) ||
				result.HybridKeyExchange != test.hybrid {
				t.Fatal("unexpected transport information")
			}
		})
	}
}
