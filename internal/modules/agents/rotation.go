package agents

import (
	"bytes"
	"context"
	"crypto/tls"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func (s *Service) RotateCredential(
	ctx context.Context,
	connection *tls.ConnectionState,
	request protocol.RotateCredentialRequest,
) (protocol.RotateCredentialResponse, error) {
	if err := request.Validate(); err != nil {
		return protocol.RotateCredentialResponse{}, ErrInvalidInput
	}

	fingerprint, err := csrPublicKeyFingerprint(request.CSR)
	if err != nil {
		return protocol.RotateCredentialResponse{}, err
	}

	var result protocol.RotateCredentialResponse
	var events []audit.Event

	requestID := auditRequestID(ctx)

	err = s.withAuthenticatedAgent(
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

			if bytes.Equal(
				auth.credential.PublicKeyFingerprint,
				fingerprint[:],
			) {
				return ErrInvalidCredential
			}

			pending, err := client.AgentCredential.
				Query().
				Where(
					agentcredential.AgentIDEQ(auth.agent.ID),
					agentcredential.StateEQ(
						agentcredential.StatePending,
					),
				).
				ForUpdate().
				Only(ctx)

			if err != nil && !ent.IsNotFound(err) {
				return ErrUnavailable
			}

			if pending != nil {
				if auth.now.Before(pending.ExpiresAt) {
					if !bytes.Equal(
						pending.PublicKeyFingerprint,
						fingerprint[:],
					) {
						return ErrCredentialRotationPending
					}

					result, err = s.pendingCredentialResponse(
						auth,
						pending,
					)

					return err
				}
			}

			keyExists, err := client.AgentCredential.
				Query().
				Where(
					func(selector *sql.Selector) {
						selector.Where(
							sql.EQ(
								selector.C(
									agentcredential.
										FieldPublicKeyFingerprint,
								),
								fingerprint[:],
							),
						)
					},
				).
				Exist(ctx)
			if err != nil {
				return ErrUnavailable
			}

			if keyExists {
				return ErrInvalidCredential
			}

			if pending != nil {
				err := client.AgentCredential.
					UpdateOneID(pending.ID).
					SetState(agentcredential.StateRevoked).
					SetRevokedAt(auth.now).
					Exec(ctx)
				if err != nil {
					return ErrUnavailable
				}

				event := systemAgentAuditEvent(
					audit.ActionAgentCredentialRevoked,
					audit.ResourceAgentCredential,
					auth.target.WorkspaceID,
					pending.ID,
					requestID,
				)

				if err := recordAudit(
					ctx,
					client,
					event,
				); err != nil {
					return err
				}

				events = append(events, event)
			}

			credentialID := uuid.New()

			identity := agentpki.CertificateIdentity{
				Identity:     auth.certificate.Identity.Identity,
				CredentialID: credentialID,
			}

			issued, err := s.authority.Issue(
				request.CSR,
				identity,
				auth.now,
			)
			if err != nil {
				return ErrUnavailable
			}

			if issued.PublicKeyFingerprint != fingerprint {
				return ErrUnavailable
			}

			err = client.AgentCredential.
				Create().
				SetID(credentialID).
				SetAgentID(auth.agent.ID).
				SetState(agentcredential.StatePending).
				SetCertificateDer(issued.CertificateDER).
				SetFingerprint(issued.Fingerprint[:]).
				SetPublicKeyFingerprint(
					issued.PublicKeyFingerprint[:],
				).
				SetIssuerFingerprint(
					issued.IssuerFingerprint[:],
				).
				SetNotBefore(issued.NotBefore).
				SetExpiresAt(issued.ExpiresAt).
				SetCreatedAt(auth.now).
				Exec(ctx)
			if err != nil {
				return ErrUnavailable
			}

			event := systemAgentAuditEvent(
				audit.ActionAgentCredentialIssued,
				audit.ResourceAgentCredential,
				auth.target.WorkspaceID,
				credentialID,
				requestID,
			)

			if err := recordAudit(
				ctx,
				client,
				event,
			); err != nil {
				return err
			}

			events = append(events, event)

			result = protocol.RotateCredentialResponse{
				Credential: protocol.Credential{
					ID: credentialID,
					CertificateChain: [][]byte{
						issued.CertificateDER,
						s.authority.CertificateDER(),
					},
					ExpiresAt: issued.ExpiresAt,
				},
			}

			if err := result.Validate(); err != nil {
				return ErrUnavailable
			}

			return nil
		},
	)
	if err != nil {
		return protocol.RotateCredentialResponse{}, err
	}

	for _, event := range events {
		logCommittedMutation(ctx, event)
	}

	return result, nil
}

func (s *Service) pendingCredentialResponse(
	auth authenticatedAgent,
	pending *ent.AgentCredential,
) (protocol.RotateCredentialResponse, error) {
	verified, err := s.authority.VerifyClientCertificate(
		pending.CertificateDer,
		auth.now,
	)
	if err != nil {
		return protocol.RotateCredentialResponse{}, ErrUnavailable
	}

	if verified.Identity.Identity !=
		auth.certificate.Identity.Identity {
		return protocol.RotateCredentialResponse{}, ErrUnavailable
	}

	if !validStoredCredential(
		pending,
		verified,
		pending.CertificateDer,
		auth.now,
		true,
	) {
		return protocol.RotateCredentialResponse{}, ErrUnavailable
	}

	result := protocol.RotateCredentialResponse{
		Credential: protocol.Credential{
			ID: pending.ID,
			CertificateChain: [][]byte{
				bytes.Clone(pending.CertificateDer),
				s.authority.CertificateDER(),
			},
			ExpiresAt: pending.ExpiresAt,
		},
	}

	if err := result.Validate(); err != nil {
		return protocol.RotateCredentialResponse{}, ErrUnavailable
	}

	return result, nil
}
