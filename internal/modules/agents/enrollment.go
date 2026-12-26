package agents

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentenrollmenttoken"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

func (s *Service) Enroll(
	ctx context.Context,
	rawToken string,
	request protocol.EnrollmentRequest,
) (protocol.EnrollmentResponse, error) {
	if s == nil || s.client == nil || s.authority == nil {
		return protocol.EnrollmentResponse{}, ErrUnavailable
	}

	tokenHash, err := security.HashEnrollmentToken(rawToken)
	if err != nil {
		return protocol.EnrollmentResponse{}, ErrInvalidEnrollmentToken
	}

	if err := request.Validate(); err != nil {
		return protocol.EnrollmentResponse{}, ErrInvalidInput
	}

	version, err := protocol.NegotiateVersion(
		request.SupportedVersions,
	)
	if err != nil {
		return protocol.EnrollmentResponse{}, ErrInvalidInput
	}

	keyFingerprint, err := csrPublicKeyFingerprint(
		request.CSR,
	)
	if err != nil {
		return protocol.EnrollmentResponse{}, err
	}

	var result protocol.EnrollmentResponse
	var events []audit.Event

	requestID := auditRequestID(ctx)

	matchTokenHash := func(selector *sql.Selector) {
		selector.Where(
			sql.EQ(
				selector.C(agentenrollmenttoken.FieldTokenHash),
				tokenHash[:],
			),
		)
	}

	err = database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			candidate, err := txClient.AgentEnrollmentToken.
				Query().
				Where(matchTokenHash).
				WithTarget().
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrInvalidEnrollmentToken
			}

			if err != nil {
				return ErrUnavailable
			}

			if candidate.Edges.Target == nil ||
				!usableEnrollmentToken(
					candidate,
					s.now().UTC(),
				) {
				return ErrInvalidEnrollmentToken
			}

			target, err := lockTarget(
				ctx,
				txClient,
				candidate.Edges.Target.WorkspaceID,
				candidate.TargetID,
			)

			if err == ErrTargetNotFound {
				return ErrInvalidEnrollmentToken
			}

			if err != nil {
				return err
			}

			if target.ArchivedAt != nil {
				return ErrInvalidEnrollmentToken
			}

			if err := requireAdmin(
				ctx,
				txClient,
				candidate.CreatedBy,
				target.WorkspaceID,
				true,
			); err != nil {
				if err == ErrAccessDenied {
					return ErrInvalidEnrollmentToken
				}

				return err
			}

			token, err := txClient.AgentEnrollmentToken.
				Query().
				Where(
					agentenrollmenttoken.IDEQ(candidate.ID),
					agentenrollmenttoken.TargetIDEQ(target.ID),
					matchTokenHash,
				).
				ForUpdate().
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrInvalidEnrollmentToken
			}

			if err != nil {
				return ErrUnavailable
			}

			now := s.now().UTC().Truncate(time.Microsecond)

			if !usableEnrollmentToken(token, now) {
				return ErrInvalidEnrollmentToken
			}

			enrolled, err := txClient.Agent.
				Query().
				Where(
					agent.TargetIDEQ(target.ID),
					agent.RevokedAtIsNil(),
				).
				Exist(ctx)
			if err != nil {
				return ErrUnavailable
			}

			if enrolled {
				return ErrInvalidEnrollmentToken
			}

			keyExists, err := txClient.AgentCredential.
				Query().
				Where(func(selector *sql.Selector) {
					selector.Where(
						sql.EQ(
							selector.C(
								agentcredential.FieldPublicKeyFingerprint,
							),
							keyFingerprint[:],
						),
					)
				}).
				Exist(ctx)
			if err != nil {
				return ErrUnavailable
			}

			if keyExists {
				return ErrInvalidCredential
			}

			identity := protocol.Identity{
				AgentID:     uuid.New(),
				WorkspaceID: target.WorkspaceID,
				TargetID:    target.ID,
			}

			credentialID := uuid.New()

			issued, err := s.authority.Issue(
				request.CSR,
				agentpki.CertificateIdentity{
					Identity:     identity,
					CredentialID: credentialID,
				},
				now,
			)

			if err != nil ||
				issued.PublicKeyFingerprint != keyFingerprint {
				return ErrUnavailable
			}

			err = txClient.Agent.
				Create().
				SetID(identity.AgentID).
				SetTargetID(target.ID).
				SetCreatedAt(now).
				SetUpdatedAt(now).
				Exec(ctx)
			if err != nil {
				return ErrUnavailable
			}

			err = txClient.AgentCredential.
				Create().
				SetID(credentialID).
				SetAgentID(identity.AgentID).
				SetCertificateDer(issued.CertificateDER).
				SetFingerprint(issued.Fingerprint[:]).
				SetPublicKeyFingerprint(
					issued.PublicKeyFingerprint[:],
				).
				SetIssuerFingerprint(
					issued.IssuerFingerprint[:],
				).
				SetState(agentcredential.StateActive).
				SetNotBefore(issued.NotBefore).
				SetExpiresAt(issued.ExpiresAt).
				SetCreatedAt(now).
				SetActivatedAt(now).
				Exec(ctx)
			if err != nil {
				return ErrUnavailable
			}

			err = txClient.AgentEnrollmentToken.
				UpdateOneID(token.ID).
				SetConsumedAt(now).
				Exec(ctx)
			if err != nil {
				return ErrUnavailable
			}

			events = []audit.Event{
				systemAgentAuditEvent(
					audit.ActionAgentEnrollmentTokenConsumed,
					audit.ResourceAgentEnrollmentToken,
					target.WorkspaceID,
					token.ID,
					requestID,
				),
				systemAgentAuditEvent(
					audit.ActionAgentEnrolled,
					audit.ResourceAgent,
					target.WorkspaceID,
					identity.AgentID,
					requestID,
				),
				systemAgentAuditEvent(
					audit.ActionAgentCredentialIssued,
					audit.ResourceAgentCredential,
					target.WorkspaceID,
					credentialID,
					requestID,
				),
				systemAgentAuditEvent(
					audit.ActionAgentCredentialActivated,
					audit.ResourceAgentCredential,
					target.WorkspaceID,
					credentialID,
					requestID,
				),
			}

			for _, event := range events {
				if err := recordAudit(
					ctx,
					txClient,
					event,
				); err != nil {
					return err
				}
			}

			result = protocol.EnrollmentResponse{
				Version:  version,
				Identity: identity,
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
		return protocol.EnrollmentResponse{}, sanitizeError(err)
	}

	for _, event := range events {
		logCommittedMutation(ctx, event)
	}

	return result, nil
}

func usableEnrollmentToken(
	token *ent.AgentEnrollmentToken,
	now time.Time,
) bool {
	return token != nil &&
		token.ConsumedAt == nil &&
		token.RevokedAt == nil &&
		!now.Before(token.CreatedAt) &&
		now.Before(token.ExpiresAt)
}

func csrPublicKeyFingerprint(
	csr []byte,
) ([sha256.Size]byte, error) {
	publicKey, err := agentpki.ParseCSR(csr)
	if err != nil {
		return [sha256.Size]byte{}, ErrInvalidCredential
	}

	der, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return [sha256.Size]byte{}, ErrInvalidCredential
	}

	return sha256.Sum256(der), nil
}

func systemAgentAuditEvent(
	action audit.Action,
	resourceType audit.ResourceType,
	workspaceID uuid.UUID,
	resourceID uuid.UUID,
	requestID uuid.UUID,
) audit.Event {
	return audit.Event{
		WorkspaceID:  workspaceID,
		ActorType:    auditevent.ActorTypeSystem,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    requestID,
	}
}
