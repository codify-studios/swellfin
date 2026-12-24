package environments

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) BindTarget(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
	targetID uuid.UUID,
) (BindingResult, error) {
	if targetID == uuid.Nil {
		return BindingResult{}, ErrInvalidInput
	}

	return s.setTarget(
		ctx, userID, workspaceID, projectID, environmentID, &targetID,
	)
}

func (s *Service) UnbindTarget(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
) (BindingResult, error) {
	return s.setTarget(
		ctx, userID, workspaceID, projectID, environmentID, nil,
	)
}

func (s *Service) setTarget(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
	targetID *uuid.UUID,
) (BindingResult, error) {
	if environmentID == uuid.Nil {
		return BindingResult{}, ErrInvalidInput
	}

	action := audit.ActionEnvironmentTargetUnbound

	if targetID != nil {
		action = audit.ActionEnvironmentTargetBound
	}

	var result BindingResult

	err := s.withMutation(
		ctx,
		userID,
		workspaceID,
		projectID,
		[]workspacemembership.Role{
			workspacemembership.RoleOwner,
			workspacemembership.RoleAdmin,
		},
		func(txClient *ent.Client) error {
			// withMutation already authorizes access and locks the active
			// parent project. Lock the environment next and target last.
			record, err := findEnvironmentForMutation(
				ctx,
				txClient,
				projectID,
				environmentID,
			)
			if err != nil {
				return err
			}

			if record.ArchivedAt != nil {
				return fmt.Errorf("%w: environment is archived", ErrConflict)
			}

			if targetID != nil {
				err := targets.LockForBinding(
					ctx, txClient, workspaceID, *targetID,
				)
				if errors.Is(err, targets.ErrNotFound) {
					// Use a single generic not-found response for absent
					// and foreign-workspace target IDs.
					return ErrNotFound
				}
				if errors.Is(err, targets.ErrConflict) {
					return fmt.Errorf("%w: target is unavailable for binding", ErrConflict)
				}
				if errors.Is(err, targets.ErrInvalidInput) {
					return ErrInvalidInput
				}
				if err != nil {
					return err
				}
			}

			if sameTarget(record.DeploymentTargetID, targetID) {
				result = BindingResult{
					Environment: toSummary(workspaceID, record),
				}

				return nil
			}

			mutation := txClient.Environment.UpdateOne(record)

			if targetID == nil {
				mutation.ClearDeploymentTargetID()
			} else {
				mutation.SetDeploymentTargetID(*targetID)
			}

			updated, err := mutation.Save(ctx)

			if database.IsConstraintError(err) {
				return fmt.Errorf("%w: database constraint violated", ErrConflict)
			}

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return fmt.Errorf("update environment target binding: %w", err)
			}

			if err := recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				environmentID,
				action,
			); err != nil {
				return err
			}

			result = BindingResult{
				Environment: toSummary(workspaceID, updated),
				Changed:     true,
			}

			return nil
		},
	)
	if err != nil {
		return BindingResult{}, err
	}

	if result.Changed {
		logMutation(
			ctx,
			action,
			workspaceID,
			projectID,
			environmentID.String(),
			userID,
		)
	}

	return result, nil
}

func sameTarget(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}

	return *a == *b
}
