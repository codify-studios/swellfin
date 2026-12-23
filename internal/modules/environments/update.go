package environments

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) Update(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
	input UpdateInput,
) (UpdateResult, error) {
	if environmentID == uuid.Nil {
		return UpdateResult{}, ErrInvalidInput
	}

	var result UpdateResult

	err := s.withMutation(
		ctx,
		userID,
		workspaceID,
		projectID,
		[]workspacemembership.Role{
			workspacemembership.RoleOwner,
			workspacemembership.RoleAdmin,
			workspacemembership.RoleMember,
		},
		func(txClient *ent.Client) error {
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
				return fmt.Errorf(
					"%w: environment is archived",
					ErrConflict,
				)
			}

			validated, err := validateCreateInput(
				CreateInput(input),
			)
			if err != nil {
				return err
			}

			if record.Name == validated.Name &&
				record.Slug == validated.Slug &&
				record.Description == validated.Description {
				result = UpdateResult{
					Environment: toSummary(
						workspaceID,
						record,
					),
					Changed: false,
				}

				return nil
			}

			updated, err := txClient.Environment.
				UpdateOne(record).
				SetName(validated.Name).
				SetSlug(validated.Slug).
				SetDescription(validated.Description).
				Save(ctx)

			if ent.IsConstraintError(err) {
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
					"update environment: %w",
					err,
				)
			}

			err = recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				environmentID,
				audit.ActionEnvironmentUpdated,
			)
			if err != nil {
				return err
			}

			result = UpdateResult{
				Environment: toSummary(
					workspaceID,
					updated,
				),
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
			audit.ActionEnvironmentUpdated,
			workspaceID,
			projectID,
			environmentID.String(),
			userID,
		)
	}

	return result, nil
}
