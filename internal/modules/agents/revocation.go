package agents

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/agent/protocol"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentenrollmenttoken"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
)

func (s *Service) RevokeAgent(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	agentID uuid.UUID,
) (AgentSummary, error) {
	if agentID == uuid.Nil {
		return AgentSummary{}, ErrInvalidInput
	}

	var result AgentSummary
	var events []audit.Event

	requestID := auditRequestID(ctx)

	err := s.withTargetMutation(
		ctx,
		userID,
		workspaceID,
		targetID,
		func(
			client *ent.Client,
			target *ent.DeploymentTarget,
		) error {
			record, err := client.Agent.Query().
				Where(
					agent.IDEQ(agentID),
					agent.TargetIDEQ(target.ID),
				).
				ForUpdate().
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrAgentNotFound
			}
			if err != nil {
				return ErrUnavailable
			}

			if record.RevokedAt != nil {
				result = summarizeAgent(target, record)
				return nil
			}

			now := s.now().UTC().Truncate(time.Microsecond)

			credentials, err := client.AgentCredential.
				Query().
				Where(
					agentcredential.AgentIDEQ(record.ID),
					agentcredential.StateIn(
						agentcredential.StateActive,
						agentcredential.StatePending,
					),
				).
				ForUpdate().
				All(ctx)
			if err != nil {
				return ErrUnavailable
			}

			for _, credential := range credentials {
				if err := client.AgentCredential.
					UpdateOneID(credential.ID).
					SetState(agentcredential.StateRevoked).
					SetRevokedAt(now).
					Exec(ctx); err != nil {
					return ErrUnavailable
				}

				event := userAgentAuditEvent(
					audit.ActionAgentCredentialRevoked,
					audit.ResourceAgentCredential,
					workspaceID,
					credential.ID,
					userID,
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

			tokens, err := client.AgentEnrollmentToken.
				Query().
				Where(
					agentenrollmenttoken.TargetIDEQ(target.ID),
					agentenrollmenttoken.ConsumedAtIsNil(),
					agentenrollmenttoken.RevokedAtIsNil(),
				).
				ForUpdate().
				All(ctx)
			if err != nil {
				return ErrUnavailable
			}

			for _, token := range tokens {
				if err := client.AgentEnrollmentToken.
					UpdateOneID(token.ID).
					SetRevokedAt(now).
					Exec(ctx); err != nil {
					return ErrUnavailable
				}

				event := userAgentAuditEvent(
					audit.ActionAgentEnrollmentTokenRevoked,
					audit.ResourceAgentEnrollmentToken,
					workspaceID,
					token.ID,
					userID,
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

			record, err = client.Agent.
				UpdateOneID(record.ID).
				SetRevokedAt(now).
				SetUpdatedAt(now).
				ClearSessionID().
				ClearProtocolVersion().
				ClearSessionStartedAt().
				Save(ctx)
			if err != nil {
				return ErrUnavailable
			}

			event := userAgentAuditEvent(
				audit.ActionAgentRevoked,
				audit.ResourceAgent,
				workspaceID,
				record.ID,
				userID,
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

			result = summarizeAgent(target, record)

			return nil
		},
	)
	if err != nil {
		return AgentSummary{}, err
	}

	for _, event := range events {
		logCommittedMutation(ctx, event)
	}

	return result, nil
}

func summarizeAgent(
	target *ent.DeploymentTarget,
	record *ent.Agent,
) AgentSummary {
	var version *protocol.Version

	if record.ProtocolVersion != nil {
		value := protocol.Version(*record.ProtocolVersion)
		version = &value
	}

	return AgentSummary{
		Identity: protocol.Identity{
			AgentID:     record.ID,
			WorkspaceID: target.WorkspaceID,
			TargetID:    target.ID,
		},
		ProtocolVersion:  version,
		AgentVersion:     record.AgentVersion,
		SessionStartedAt: record.SessionStartedAt,
		LastSeenAt:       record.LastSeenAt,
		CreatedAt:        record.CreatedAt,
		UpdatedAt:        record.UpdatedAt,
		RevokedAt:        record.RevokedAt,
	}
}

func userAgentAuditEvent(
	action audit.Action,
	resourceType audit.ResourceType,
	workspaceID uuid.UUID,
	resourceID uuid.UUID,
	userID uuid.UUID,
	requestID uuid.UUID,
) audit.Event {
	return audit.Event{
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		WorkspaceID:  workspaceID,
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      userID,
		RequestID:    requestID,
		Outcome:      auditevent.OutcomeSuccess,
	}
}
