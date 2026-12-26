package agents

import (
	"context"
	"crypto/tls"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
)

const SessionIdleTimeout = 3 * protocol.HeartbeatInterval

func (s *Service) Hello(
	ctx context.Context,
	connection *tls.ConnectionState,
	request protocol.HelloRequest,
) (protocol.HelloResponse, error) {
	if err := request.Validate(); err != nil {
		return protocol.HelloResponse{}, ErrInvalidInput
	}

	version, err := protocol.NegotiateVersion(
		request.SupportedVersions,
	)
	if err != nil {
		return protocol.HelloResponse{}, ErrInvalidInput
	}

	var result protocol.HelloResponse
	var events []audit.Event

	requestID := auditRequestID(ctx)

	err = s.withAuthenticatedAgent(
		ctx,
		connection,
		true,
		func(
			client *ent.Client,
			auth authenticatedAgent,
		) error {
			if auth.agent.LastSeenAt != nil &&
				auth.now.Before(*auth.agent.LastSeenAt) {
				return ErrUnavailable
			}

			if auth.credential.State ==
				agentcredential.StatePending {
				activationEvents, err := activatePendingCredential(
					ctx,
					client,
					auth,
					requestID,
				)
				if err != nil {
					return err
				}

				events = append(events, activationEvents...)
			}

			sessionID := uuid.New()

			err := client.Agent.
				UpdateOneID(auth.agent.ID).
				SetSessionID(sessionID).
				SetProtocolVersion(int(version)).
				SetAgentVersion(request.AgentVersion).
				SetSessionStartedAt(auth.now).
				SetLastSeenAt(auth.now).
				SetUpdatedAt(auth.now).
				Exec(ctx)
			if err != nil {
				return ErrUnavailable
			}

			result = protocol.HelloResponse{
				Version:   version,
				SessionID: sessionID,
				Identity:  auth.certificate.Identity.Identity,
				HeartbeatIntervalSeconds: int(
					protocol.HeartbeatInterval.Seconds(),
				),
				Transport: transportInfo(connection),
			}

			if err := result.Validate(); err != nil {
				return ErrUnavailable
			}

			return nil
		},
	)
	if err != nil {
		return protocol.HelloResponse{}, err
	}

	for _, event := range events {
		logCommittedMutation(ctx, event)
	}

	return result, nil
}

func (s *Service) Heartbeat(
	ctx context.Context,
	connection *tls.ConnectionState,
	request protocol.HeartbeatRequest,
) (protocol.HeartbeatResponse, error) {
	if err := request.Validate(); err != nil {
		return protocol.HeartbeatResponse{}, ErrInvalidInput
	}

	var result protocol.HeartbeatResponse

	err := s.withAuthenticatedAgent(
		ctx,
		connection,
		false,
		func(
			client *ent.Client,
			auth authenticatedAgent,
		) error {
			if err := requireSession(
				auth,
				request.Session,
			); err != nil {
				return err
			}

			err := client.Agent.
				UpdateOneID(auth.agent.ID).
				SetLastSeenAt(auth.now).
				SetUpdatedAt(auth.now).
				Exec(ctx)
			if err != nil {
				return ErrUnavailable
			}

			result = protocol.HeartbeatResponse{
				ServerTime: auth.now,
				Transport:  transportInfo(connection),
			}

			return nil
		},
	)
	if err != nil {
		return protocol.HeartbeatResponse{}, err
	}

	return result, nil
}

func requireSession(
	auth authenticatedAgent,
	session protocol.SessionRef,
) error {
	if err := session.Validate(); err != nil {
		return ErrInvalidSession
	}

	record := auth.agent

	if record == nil ||
		record.SessionID == nil ||
		record.ProtocolVersion == nil ||
		record.SessionStartedAt == nil ||
		record.LastSeenAt == nil {
		return ErrInvalidSession
	}

	if *record.SessionID != session.SessionID ||
		*record.ProtocolVersion != int(session.Version) {
		return ErrInvalidSession
	}

	if record.LastSeenAt.Before(*record.SessionStartedAt) ||
		auth.now.Before(*record.LastSeenAt) {
		return ErrInvalidSession
	}

	if !auth.now.Before(
		record.LastSeenAt.Add(SessionIdleTimeout),
	) {
		return ErrInvalidSession
	}

	return nil
}

func activatePendingCredential(
	ctx context.Context,
	client *ent.Client,
	auth authenticatedAgent,
	requestID uuid.UUID,
) ([]audit.Event, error) {
	if auth.credential.State != agentcredential.StatePending {
		return nil, ErrInvalidCredential
	}

	active, err := client.AgentCredential.
		Query().
		Where(
			agentcredential.AgentIDEQ(auth.agent.ID),
			agentcredential.StateEQ(agentcredential.StateActive),
		).
		ForUpdate().
		Only(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}

	err = client.AgentCredential.
		UpdateOneID(active.ID).
		SetState(agentcredential.StateRevoked).
		SetRevokedAt(auth.now).
		Exec(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}

	err = client.AgentCredential.
		UpdateOneID(auth.credential.ID).
		SetState(agentcredential.StateActive).
		SetActivatedAt(auth.now).
		Exec(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}

	events := []audit.Event{
		systemAgentAuditEvent(
			audit.ActionAgentCredentialRevoked,
			audit.ResourceAgentCredential,
			auth.target.WorkspaceID,
			active.ID,
			requestID,
		),
		systemAgentAuditEvent(
			audit.ActionAgentCredentialActivated,
			audit.ResourceAgentCredential,
			auth.target.WorkspaceID,
			auth.credential.ID,
			requestID,
		),
	}

	for _, event := range events {
		if err := recordAudit(
			ctx,
			client,
			event,
		); err != nil {
			return nil, err
		}
	}

	return events, nil
}

func transportInfo(
	connection *tls.ConnectionState,
) protocol.TransportInfo {
	if connection == nil {
		return protocol.TransportInfo{}
	}

	hybrid := false

	switch connection.CurveID {
	case tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
		tls.SecP384r1MLKEM1024:
		hybrid = true
	}

	return protocol.TransportInfo{
		TLSVersion:        connection.Version,
		KeyExchangeGroup:  uint16(connection.CurveID),
		HybridKeyExchange: hybrid,
	}
}
