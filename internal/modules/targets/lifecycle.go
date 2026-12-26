package targets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentenrollmenttoken"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func (s *Service) Archive(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
) (LifecycleResult, error) {
	return s.setArchived(ctx, userID, workspaceID, targetID, true)
}

func (s *Service) Restore(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
) (LifecycleResult, error) {
	return s.setArchived(ctx, userID, workspaceID, targetID, false)
}

func (s *Service) setArchived(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	archived bool,
) (LifecycleResult, error) {
	if targetID == uuid.Nil {
		return LifecycleResult{}, ErrInvalidInput
	}

	if logging.RequestID(ctx) == uuid.Nil {
		ctx = logging.WithRequestID(ctx, uuid.New())
	}

	action := audit.ActionTargetRestored
	if archived {
		action = audit.ActionTargetArchived
	}

	var result LifecycleResult
	var revokedTokenIDs []uuid.UUID

	err := s.withMutation(
		ctx,
		userID,
		workspaceID,
		func(txClient *ent.Client) error {
			record, err := findTarget(
				ctx,
				txClient,
				workspaceID,
				targetID,
				true,
			)
			if err != nil {
				return err
			}

			if err := requireLifecycleAdmin(
				ctx,
				txClient,
				userID,
				workspaceID,
			); err != nil {
				return err
			}

			if (record.ArchivedAt != nil) == archived {
				result = LifecycleResult{
					Target: toSummary(record),
				}

				return nil
			}

			// Agent enrollment, authentication and revocation
			// acquire the same deployment target row lock.
			enrolled, err := txClient.Agent.
				Query().
				Where(
					agent.TargetIDEQ(targetID),
					agent.RevokedAtIsNil(),
				).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf(
					"check deployment target agents: %w",
					err,
				)
			}

			if enrolled {
				return fmt.Errorf(
					"%w: target has a non-revoked agent",
					ErrConflict,
				)
			}

			now := time.Now().UTC().Truncate(time.Microsecond)

			mutation := txClient.DeploymentTarget.UpdateOne(record)

			if archived {
				// BindTarget acquires the same target row lock before writing
				// its environment reference. Do not lock environment rows here:
				// bindings already hold their project/environment locks.
				referenced, err := txClient.Environment.
					Query().
					Where(environment.DeploymentTargetIDEQ(targetID)).
					Exist(ctx)
				if err != nil {
					return fmt.Errorf(
						"check deployment target references: %w",
						err,
					)
				}

				if referenced {
					return fmt.Errorf(
						"%w: target is assigned to one or more environments",
						ErrConflict,
					)
				}

				mutation.SetArchivedAt(now)
			} else {
				mutation.ClearArchivedAt()
			}

			revokedTokenIDs, err = revokeTargetEnrollmentTokens(
				ctx,
				txClient,
				userID,
				workspaceID,
				targetID,
				now,
			)
			if err != nil {
				return err
			}

			updated, err := mutation.Save(ctx)

			if database.IsConstraintError(err) {
				return fmt.Errorf(
					"%w: database constraint violated",
					ErrConflict,
				)
			}

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return fmt.Errorf(
					"update deployment target lifecycle: %w",
					err,
				)
			}

			if err := recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				targetID,
				action,
			); err != nil {
				return err
			}

			result = LifecycleResult{
				Target:  toSummary(updated),
				Changed: true,
			}

			return nil
		},
	)
	if err != nil {
		return LifecycleResult{}, err
	}

	for _, tokenID := range revokedTokenIDs {
		slog.InfoContext(
			ctx,
			"agent mutation committed",
			"action", string(audit.ActionAgentEnrollmentTokenRevoked),
			"workspace_id", workspaceID.String(),
			"resource_type", string(audit.ResourceAgentEnrollmentToken),
			"resource_id", tokenID.String(),
			"actor_type", string(auditevent.ActorTypeUser),
			"actor_id", userID.String(),
			"request_id", logging.RequestID(ctx).String(),
		)
	}

	if result.Changed {
		logMutation(
			ctx,
			action,
			workspaceID,
			result.Target.ID,
			userID,
		)
	}

	return result, nil
}

func requireLifecycleAdmin(
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	workspaceID uuid.UUID,
) error {
	membership, err := client.WorkspaceMembership.
		Query().
		Where(
			workspacemembership.UserIDEQ(userID),
			workspacemembership.WorkspaceIDEQ(workspaceID),
		).
		ForUpdate().
		Only(ctx)

	if ent.IsNotFound(err) {
		return workspaces.ErrAccessDenied
	}

	if err != nil {
		return fmt.Errorf(
			"check target lifecycle membership: %w",
			err,
		)
	}

	switch membership.Role {
	case workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin:
		return nil

	default:
		return workspaces.ErrAccessDenied
	}
}

func revokeTargetEnrollmentTokens(
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	now time.Time,
) ([]uuid.UUID, error) {
	tokens, err := client.AgentEnrollmentToken.
		Query().
		Where(
			agentenrollmenttoken.TargetIDEQ(targetID),
			agentenrollmenttoken.ConsumedAtIsNil(),
			agentenrollmenttoken.RevokedAtIsNil(),
		).
		ForUpdate().
		All(ctx)
	if err != nil {
		return nil, errors.New(
			"query target enrollment tokens",
		)
	}

	revoked := make([]uuid.UUID, 0, len(tokens))

	for _, token := range tokens {
		err := client.AgentEnrollmentToken.
			UpdateOneID(token.ID).
			SetRevokedAt(now).
			Exec(ctx)
		if err != nil {
			return nil, errors.New(
				"revoke target enrollment token",
			)
		}

		err = audit.NewService(client).Record(
			ctx,
			audit.Event{
				WorkspaceID:  workspaceID,
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      userID,
				Action:       audit.ActionAgentEnrollmentTokenRevoked,
				ResourceType: audit.ResourceAgentEnrollmentToken,
				ResourceID:   token.ID,
				Outcome:      auditevent.OutcomeSuccess,
				RequestID:    logging.RequestID(ctx),
			},
		)
		if err != nil {
			return nil, errors.New(
				"audit target enrollment token revocation",
			)
		}

		revoked = append(revoked, token.ID)
	}

	return revoked, nil
}
