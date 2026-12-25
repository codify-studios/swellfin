package environments

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) Delete(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
	input DeleteInput,
) (DeleteResult, error) {
	if environmentID == uuid.Nil ||
		input.ConfirmationSlug == "" {
		return DeleteResult{}, ErrInvalidInput
	}

	var result DeleteResult

	err := s.withMutation(
		ctx,
		userID,
		workspaceID,
		projectID,
		[]workspacemembership.Role{
			workspacemembership.RoleOwner,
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

			if record.ArchivedAt == nil {
				return fmt.Errorf(
					"%w: environment must be archived before deletion",
					ErrConflict,
				)
			}

			if input.ConfirmationSlug != record.Slug {
				return fmt.Errorf(
					"%w: environment slug confirmation does not match",
					ErrInvalidInput,
				)
			}

			hasSecrets, err := txClient.Secret.
				Query().
				Where(
					secret.EnvironmentIDEQ(environmentID),
				).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf(
					"check environment secret dependencies: %w",
					err,
				)
			}

			if hasSecrets {
				return fmt.Errorf(
					"%w: environment contains secrets",
					ErrConflict,
				)
			}

			count, err := txClient.Environment.
				Delete().
				Where(
					environment.IDEQ(environmentID),
					environment.ProjectIDEQ(projectID),
					environment.SlugEQ(record.Slug),
					environment.ArchivedAtEQ(
						*record.ArchivedAt,
					),
					environment.UpdatedAtEQ(
						record.UpdatedAt,
					),
				).
				Exec(ctx)

			if database.IsConstraintError(err) {
				return fmt.Errorf(
					"%w: database constraint violated",
					ErrConflict,
				)
			}

			if err != nil {
				return fmt.Errorf(
					"delete environment: %w",
					err,
				)
			}

			if count != 1 {
				return fmt.Errorf(
					"%w: environment changed concurrently",
					ErrConflict,
				)
			}

			err = recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				environmentID,
				audit.ActionEnvironmentDeleted,
			)
			if err != nil {
				return err
			}

			result = DeleteResult{
				WorkspaceID:   workspaceID.String(),
				ProjectID:     projectID.String(),
				EnvironmentID: environmentID.String(),
			}

			return nil
		},
	)
	if err != nil {
		return DeleteResult{}, err
	}

	logMutation(
		ctx,
		audit.ActionEnvironmentDeleted,
		workspaceID,
		projectID,
		environmentID.String(),
		userID,
	)

	return result, nil
}
