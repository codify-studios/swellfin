package agents

import (
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func testAgentTLSConnection(
	t *testing.T,
	f agentFixture,
	privateKey ed25519.PrivateKey,
	credential protocol.Credential,
) *tls.ConnectionState {
	t.Helper()

	states := make(chan tls.ConnectionState, 1)

	server := httptest.NewUnstartedServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			if r.TLS == nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			states <- *r.TLS

			w.WriteHeader(http.StatusNoContent)
		}),
	)

	server.TLS = &tls.Config{
		MinVersion:             tls.VersionTLS13,
		ClientAuth:             tls.RequireAndVerifyClientCert,
		ClientCAs:              f.authority.ClientCAPool(),
		SessionTicketsDisabled: true,
	}

	server.StartTLS()
	defer server.Close()

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			RootCAs:    roots,
			Certificates: []tls.Certificate{
				{
					Certificate: credential.CertificateChain,
					PrivateKey:  privateKey,
				},
			},
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
	}

	request, err := http.NewRequestWithContext(
		f.ctx,
		http.MethodGet,
		server.URL,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		t.Fatalf(
			"unexpected TLS test response: %d",
			response.StatusCode,
		)
	}

	select {
	case state := <-states:
		return &state

	case <-f.ctx.Done():
		t.Fatal("waiting for TLS connection state")
		return nil
	}
}

func createAuthenticatedTestAgent(
	t *testing.T,
	f agentFixture,
) (protocol.EnrollmentResponse, *tls.ConnectionState) {
	t.Helper()

	token := createTestEnrollmentToken(
		t,
		f,
		f.ownerID,
		f.workspaceID,
		f.targetID,
		DefaultEnrollmentTokenTTL,
	)

	privateKey, request := newEnrollmentRequest(t)

	response, err := f.service.Enroll(
		f.ctx,
		token.Token.Reveal(),
		request,
	)
	if err != nil {
		t.Fatal(err)
	}

	connection := testAgentTLSConnection(
		t,
		f,
		privateKey,
		response.Credential,
	)

	return response, connection
}

func requireAgentAuthenticationRejected(
	t *testing.T,
	f agentFixture,
	connection *tls.ConnectionState,
	allowPending bool,
	expectedErr error,
) {
	t.Helper()

	called := false

	err := f.service.withAuthenticatedAgent(
		f.ctx,
		connection,
		allowPending,
		func(
			_ *ent.Client,
			_ authenticatedAgent,
		) error {
			called = true
			return nil
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected %v, got %v",
			expectedErr,
			err,
		)
	}

	if called {
		t.Fatal("unauthorized callback was executed")
	}
}

func TestAgentAuthenticationIntegration(t *testing.T) {
	f := newAgentFixture(t)

	response, connection := createAuthenticatedTestAgent(t, f)

	t.Log("authenticating a registered agent over mTLS")

	called := false

	err := f.service.withAuthenticatedAgent(
		f.ctx,
		connection,
		false,
		func(
			_ *ent.Client,
			auth authenticatedAgent,
		) error {
			called = true

			if auth.target.ID != f.targetID ||
				auth.target.WorkspaceID != f.workspaceID {
				t.Fatal("unexpected authenticated target")
			}

			if auth.agent.ID != response.Identity.AgentID {
				t.Fatal("unexpected authenticated agent")
			}

			if auth.credential.ID != response.Credential.ID {
				t.Fatal("unexpected authenticated credential")
			}

			if auth.certificate.Identity.Identity !=
				response.Identity {
				t.Fatal("unexpected certificate identity")
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if !called {
		t.Fatal("authenticated callback was not executed")
	}

	t.Log("rejecting missing TLS connection state")

	requireAgentAuthenticationRejected(
		t,
		f,
		nil,
		false,
		ErrInvalidCredential,
	)

	tests := []struct {
		name      string
		configure func(*tls.ConnectionState)
	}{
		{
			"incomplete handshake",
			func(state *tls.ConnectionState) {
				state.HandshakeComplete = false
			},
		},
		{
			"TLS 1.2",
			func(state *tls.ConnectionState) {
				state.Version = tls.VersionTLS12
			},
		},
		{
			"resumed connection",
			func(state *tls.ConnectionState) {
				state.DidResume = true
			},
		},
		{
			"missing client certificate",
			func(state *tls.ConnectionState) {
				state.PeerCertificates = nil
			},
		},
		{
			"unverified client certificate",
			func(state *tls.ConnectionState) {
				state.VerifiedChains = nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			invalid := *connection

			test.configure(&invalid)

			requireAgentAuthenticationRejected(
				t,
				f,
				&invalid,
				false,
				ErrInvalidCredential,
			)
		})
	}
}

func TestAgentAuthenticationCredentialStates(t *testing.T) {
	f := newAgentFixture(t)

	response, connection := createAuthenticatedTestAgent(t, f)

	t.Log("rejecting pending credentials for regular operations")

	err := f.store.Client.AgentCredential.
		UpdateOneID(response.Credential.ID).
		SetState(agentcredential.StatePending).
		ClearActivatedAt().
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	requireAgentAuthenticationRejected(
		t,
		f,
		connection,
		false,
		ErrInvalidCredential,
	)

	t.Log("allowing pending credentials for activation")

	err = f.service.withAuthenticatedAgent(
		f.ctx,
		connection,
		true,
		func(
			_ *ent.Client,
			auth authenticatedAgent,
		) error {
			if auth.credential.State !=
				agentcredential.StatePending {
				t.Fatal("expected pending credential")
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("rejecting revoked credentials")

	now := time.Now().UTC().Truncate(time.Microsecond)

	err = f.store.Client.AgentCredential.
		UpdateOneID(response.Credential.ID).
		SetState(agentcredential.StateRevoked).
		SetRevokedAt(now).
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	for _, allowPending := range []bool{false, true} {
		requireAgentAuthenticationRejected(
			t,
			f,
			connection,
			allowPending,
			ErrInvalidCredential,
		)
	}
}

func TestAgentAuthenticationRevokedAgent(t *testing.T) {
	f := newAgentFixture(t)

	response, connection := createAuthenticatedTestAgent(t, f)

	err := f.store.Client.Agent.
		UpdateOneID(response.Identity.AgentID).
		SetRevokedAt(time.Now().UTC()).
		Exec(f.ctx)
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

func TestAgentAuthenticationArchivedTarget(t *testing.T) {
	f := newAgentFixture(t)

	_, connection := createAuthenticatedTestAgent(t, f)

	err := f.store.Client.DeploymentTarget.
		UpdateOneID(f.targetID).
		SetArchivedAt(time.Now().UTC()).
		Exec(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	requireAgentAuthenticationRejected(
		t,
		f,
		connection,
		false,
		ErrInvalidCredential,
	)
}

func TestAgentAuthenticationIdentityMismatch(t *testing.T) {
	f := newAgentFixture(t)

	response, _ := createAuthenticatedTestAgent(t, f)

	tests := []struct {
		name      string
		configure func(*agentpki.CertificateIdentity)
	}{
		{
			"unregistered certificate",
			func(_ *agentpki.CertificateIdentity) {},
		},
		{
			"foreign workspace",
			func(identity *agentpki.CertificateIdentity) {
				identity.Identity.WorkspaceID = f.foreignWorkspaceID
			},
		},
		{
			"foreign target",
			func(identity *agentpki.CertificateIdentity) {
				identity.Identity.TargetID = f.foreignTargetID
			},
		},
		{
			"unknown agent",
			func(identity *agentpki.CertificateIdentity) {
				identity.Identity.AgentID = uuid.New()
			},
		},
		{
			"unknown credential",
			func(identity *agentpki.CertificateIdentity) {
				identity.CredentialID = uuid.New()
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			identity := agentpki.CertificateIdentity{
				Identity:     response.Identity,
				CredentialID: response.Credential.ID,
			}

			test.configure(&identity)

			privateKey, csr, err := agentpki.GenerateKeyAndCSR()
			if err != nil {
				t.Fatal(err)
			}
			defer clear(privateKey)

			issued, err := f.authority.Issue(
				csr,
				identity,
				time.Now().UTC(),
			)
			if err != nil {
				t.Fatal(err)
			}

			connection := testAgentTLSConnection(
				t,
				f,
				privateKey,
				protocol.Credential{
					ID: identity.CredentialID,
					CertificateChain: [][]byte{
						issued.CertificateDER,
						f.authority.CertificateDER(),
					},
					ExpiresAt: issued.ExpiresAt,
				},
			)

			requireAgentAuthenticationRejected(
				t,
				f,
				connection,
				false,
				ErrInvalidCredential,
			)
		})
	}
}
