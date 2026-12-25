package projects

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) Delete(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	input DeleteInput,
) (DeleteResult, error) {
	if workspaceID == uuid.Nil ||
		projectID == uuid.Nil ||
		input.ConfirmationSlug == "" {
		return DeleteResult{}, ErrInvalidInput
	}

	var result DeleteResult

	err := database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			workspaceService := workspaces.NewService(
				txClient,
			)

			err := workspaceService.RequireRole(
				ctx,
				userID,
				workspaceID,
				workspacemembership.RoleOwner,
			)
			if err != nil {
				return err
			}

			record, err := txClient.Project.
				Query().
				Where(
					project.IDEQ(projectID),
					project.WorkspaceIDEQ(workspaceID),
				).
				ForUpdate().
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return fmt.Errorf(
					"query project for deletion: %w",
					err,
				)
			}

			if record.ArchivedAt == nil {
				return fmt.Errorf(
					"%w: project must be archived before deletion",
					ErrConflict,
				)
			}

			if input.ConfirmationSlug != record.Slug {
				return fmt.Errorf(
					"%w: project slug confirmation does not match",
					ErrInvalidInput,
				)
			}

			hasEnvironments, err := txClient.Environment.
				Query().
				Where(
					environment.ProjectIDEQ(projectID),
				).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf(
					"check project environments: %w",
					err,
				)
			}

			if hasEnvironments {
				return fmt.Errorf(
					"%w: project still contains environments",
					ErrConflict,
				)
			}

			hasSecrets, err := txClient.Secret.
				Query().
				Where(
					secret.ProjectIDEQ(projectID),
				).
				Exist(ctx)
			if err != nil {
				return fmt.Errorf(
					"check project secrets: %w",
					err,
				)
			}

			if hasSecrets {
				return fmt.Errorf(
					"%w: project still contains secrets",
					ErrConflict,
				)
			}

			count, err := txClient.Project.
				Delete().
				Where(
					project.IDEQ(projectID),
					project.WorkspaceIDEQ(workspaceID),
					project.SlugEQ(record.Slug),
					project.UpdatedAtEQ(record.UpdatedAt),
					project.ArchivedAtEQ(
						*record.ArchivedAt,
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
					"delete project: %w",
					err,
				)
			}

			if count != 1 {
				return fmt.Errorf(
					"%w: project changed concurrently",
					ErrConflict,
				)
			}

			auditService := audit.NewService(txClient)

			err = auditService.Record(ctx, audit.Event{
				WorkspaceID:  workspaceID,
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      userID,
				Action:       audit.ActionProjectDeleted,
				ResourceType: audit.ResourceProject,
				ResourceID:   projectID,
				Outcome:      auditevent.OutcomeSuccess,
			})
			if err != nil {
				return fmt.Errorf(
					"audit project deletion: %w",
					err,
				)
			}

			result = DeleteResult{
				WorkspaceID: workspaceID.String(),
				ProjectID:   projectID.String(),
			}

			return nil
		},
	)
	if err != nil {
		return DeleteResult{}, err
	}

	slog.InfoContext(
		ctx,
		"project deleted",
		"project_id", result.ProjectID,
		"workspace_id", result.WorkspaceID,
		"actor_id", userID.String(),
	)

	return result, nil
}
