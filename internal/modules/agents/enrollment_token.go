package agents

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentenrollmenttoken"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func (s *Service) CreateEnrollmentToken(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	ttl time.Duration,
) (CreateEnrollmentTokenResult, error) {
	if ttl == 0 {
		ttl = DefaultEnrollmentTokenTTL
	}

	if ttl < time.Second || ttl > MaxEnrollmentTokenTTL {
		return CreateEnrollmentTokenResult{}, ErrInvalidInput
	}

	var result CreateEnrollmentTokenResult

	events := make([]audit.Event, 0, 2)
	requestID := auditRequestID(ctx)

	err := s.withTargetMutation(
		ctx,
		userID,
		workspaceID,
		targetID,
		func(
			txClient *ent.Client,
			target *ent.DeploymentTarget,
		) error {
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
				return ErrAgentAlreadyEnrolled
			}

			now := s.now().UTC().Truncate(time.Microsecond)

			previous, err := txClient.AgentEnrollmentToken.
				Query().
				Where(
					agentenrollmenttoken.TargetIDEQ(target.ID),
					agentenrollmenttoken.ConsumedAtIsNil(),
					agentenrollmenttoken.RevokedAtIsNil(),
				).
				ForUpdate().
				Only(ctx)

			if err != nil && !ent.IsNotFound(err) {
				return ErrUnavailable
			}

			if previous != nil {
				if _, err := revokeToken(
					ctx,
					txClient,
					previous,
					now,
				); err != nil {
					return err
				}

				event := enrollmentTokenAuditEvent(
					audit.ActionAgentEnrollmentTokenRevoked,
					target,
					previous.ID,
					userID,
					requestID,
				)

				if err := recordAudit(
					ctx,
					txClient,
					event,
				); err != nil {
					return err
				}

				events = append(events, event)
			}

			token, digest := security.GenerateEnrollmentToken()

			record, err := txClient.AgentEnrollmentToken.
				Create().
				SetTargetID(target.ID).
				SetCreatedBy(userID).
				SetTokenHash(digest[:]).
				SetCreatedAt(now).
				SetExpiresAt(now.Add(ttl)).
				Save(ctx)
			if err != nil {
				return ErrUnavailable
			}

			event := enrollmentTokenAuditEvent(
				audit.ActionAgentEnrollmentTokenCreated,
				target,
				record.ID,
				userID,
				requestID,
			)

			if err := recordAudit(
				ctx,
				txClient,
				event,
			); err != nil {
				return err
			}

			events = append(events, event)

			result = CreateEnrollmentTokenResult{
				Metadata: enrollmentTokenSummary(
					target,
					record,
				),
				Token: token,
			}

			return nil
		},
	)
	if err != nil {
		return CreateEnrollmentTokenResult{}, err
	}

	for _, event := range events {
		logCommittedMutation(ctx, event)
	}

	return result, nil
}

func (s *Service) RevokeEnrollmentToken(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	tokenID uuid.UUID,
) (EnrollmentTokenSummary, error) {
	if tokenID == uuid.Nil {
		return EnrollmentTokenSummary{}, ErrInvalidInput
	}

	var result EnrollmentTokenSummary
	var event *audit.Event

	requestID := auditRequestID(ctx)

	err := s.withTargetMutation(
		ctx,
		userID,
		workspaceID,
		targetID,
		func(
			txClient *ent.Client,
			target *ent.DeploymentTarget,
		) error {
			record, err := txClient.AgentEnrollmentToken.
				Query().
				Where(
					agentenrollmenttoken.IDEQ(tokenID),
					agentenrollmenttoken.TargetIDEQ(target.ID),
				).
				ForUpdate().
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrInvalidEnrollmentToken
			}

			if err != nil {
				return ErrUnavailable
			}

			if record.ConsumedAt != nil {
				return ErrInvalidEnrollmentToken
			}

			if record.RevokedAt != nil {
				result = enrollmentTokenSummary(
					target,
					record,
				)

				return nil
			}

			now := s.now().UTC().Truncate(time.Microsecond)

			record, err = revokeToken(
				ctx,
				txClient,
				record,
				now,
			)
			if err != nil {
				return err
			}

			auditEvent := enrollmentTokenAuditEvent(
				audit.ActionAgentEnrollmentTokenRevoked,
				target,
				record.ID,
				userID,
				requestID,
			)

			if err := recordAudit(
				ctx,
				txClient,
				auditEvent,
			); err != nil {
				return err
			}

			event = &auditEvent

			result = enrollmentTokenSummary(
				target,
				record,
			)

			return nil
		},
	)
	if err != nil {
		return EnrollmentTokenSummary{}, err
	}

	if event != nil {
		logCommittedMutation(ctx, *event)
	}

	return result, nil
}

func revokeToken(
	ctx context.Context,
	txClient *ent.Client,
	record *ent.AgentEnrollmentToken,
	now time.Time,
) (*ent.AgentEnrollmentToken, error) {
	if record.ConsumedAt != nil {
		return nil, ErrInvalidEnrollmentToken
	}

	if record.RevokedAt != nil {
		return record, nil
	}

	if now.Before(record.CreatedAt) {
		return nil, ErrUnavailable
	}

	updated, err := txClient.AgentEnrollmentToken.
		UpdateOneID(record.ID).
		SetRevokedAt(now).
		Save(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}

	return updated, nil
}

func enrollmentTokenSummary(
	target *ent.DeploymentTarget,
	record *ent.AgentEnrollmentToken,
) EnrollmentTokenSummary {
	return EnrollmentTokenSummary{
		ID:          record.ID,
		WorkspaceID: target.WorkspaceID,
		TargetID:    record.TargetID,
		CreatedBy:   record.CreatedBy,
		CreatedAt:   record.CreatedAt,
		ExpiresAt:   record.ExpiresAt,
		ConsumedAt:  record.ConsumedAt,
		RevokedAt:   record.RevokedAt,
	}
}

func enrollmentTokenAuditEvent(
	action audit.Action,
	target *ent.DeploymentTarget,
	tokenID uuid.UUID,
	userID uuid.UUID,
	requestID uuid.UUID,
) audit.Event {
	return audit.Event{
		WorkspaceID:  target.WorkspaceID,
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      userID,
		Action:       action,
		ResourceType: audit.ResourceAgentEnrollmentToken,
		ResourceID:   tokenID,
		Outcome:      auditevent.OutcomeSuccess,
		RequestID:    requestID,
	}
}
