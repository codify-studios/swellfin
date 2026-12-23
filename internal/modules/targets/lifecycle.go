package targets

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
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

	action := audit.ActionTargetRestored
	if archived {
		action = audit.ActionTargetArchived
	}

	var result LifecycleResult

	err := s.withMutation(
		ctx,
		userID,
		workspaceID,
		func(txClient *ent.Client) error {
			record, err := findTarget(
				ctx, txClient, workspaceID, targetID, true,
			)
			if err != nil {
				return err
			}

			if (record.ArchivedAt != nil) == archived {
				result = LifecycleResult{
					Target: toSummary(record),
				}

				return nil
			}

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
					return fmt.Errorf("check deployment target references: %w", err)
				}

				if referenced {
					return fmt.Errorf(
						"%w: target is assigned to one or more environments",
						ErrConflict,
					)
				}

				mutation.SetArchivedAt(time.Now().UTC())
			} else {
				mutation.ClearArchivedAt()
			}

			updated, err := mutation.Save(ctx)

			if database.IsConstraintError(err) {
				return fmt.Errorf("%w: database constraint violated", ErrConflict)
			}

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return fmt.Errorf("update deployment target lifecycle: %w", err)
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

	if result.Changed {
		logMutation(ctx, action, workspaceID, result.Target.ID, userID)
	}

	return result, nil
}
