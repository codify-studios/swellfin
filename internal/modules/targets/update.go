package targets

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
)

func (s *Service) Update(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	input UpdateInput,
) (UpdateResult, error) {
	if targetID == uuid.Nil {
		return UpdateResult{}, ErrInvalidInput
	}

	var result UpdateResult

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

			if record.ArchivedAt != nil {
				return fmt.Errorf("%w: target is archived", ErrConflict)
			}

			validated, err := validateUpdateInput(input)
			if err != nil {
				return err
			}

			if record.Name == validated.Name &&
				record.Slug == validated.Slug &&
				record.Description == validated.Description {
				result = UpdateResult{
					Target: toSummary(record),
				}
				return nil
			}

			updated, err := txClient.DeploymentTarget.
				UpdateOne(record).
				SetName(validated.Name).
				SetSlug(validated.Slug).
				SetDescription(validated.Description).
				Save(ctx)

			if database.IsConstraintError(err) {
				return fmt.Errorf("%w: database constraint violated", ErrConflict)
			}

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return fmt.Errorf("update deployment target: %w", err)
			}

			if err := recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				targetID,
				audit.ActionTargetUpdated,
			); err != nil {
				return err
			}

			result = UpdateResult{
				Target:  toSummary(updated),
				Changed: true,
			}

			return nil
		},
	)
	if err != nil {
		return UpdateResult{}, err
	}

	if result.Changed {
		logMutation(
			ctx,
			audit.ActionTargetUpdated,
			workspaceID,
			result.Target.ID,
			userID,
		)
	}

	return result, nil
}
