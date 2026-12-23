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
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) Update(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	input UpdateInput,
) (UpdateResult, error) {
	if workspaceID == uuid.Nil || projectID == uuid.Nil {
		return UpdateResult{}, ErrInvalidInput
	}

	var result UpdateResult

	err := database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			workspaceService := workspaces.NewService(txClient)

			err := workspaceService.RequireRole(
				ctx,
				userID,
				workspaceID,
				workspacemembership.RoleOwner,
				workspacemembership.RoleAdmin,
				workspacemembership.RoleMember,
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
				Only(ctx)

			if ent.IsNotFound(err) {
				return ErrNotFound
			}

			if err != nil {
				return fmt.Errorf(
					"query project for update: %w",
					err,
				)
			}

			if record.ArchivedAt != nil {
				return fmt.Errorf(
					"%w: project is archived",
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
					Project: toSummary(record),
					Changed: false,
				}

				return nil
			}

			count, err := txClient.Project.
				Update().
				Where(
					project.IDEQ(projectID),
					project.WorkspaceIDEQ(workspaceID),
					project.ArchivedAtIsNil(),
					project.UpdatedAtEQ(record.UpdatedAt),
					project.NameEQ(record.Name),
					project.SlugEQ(record.Slug),
					project.DescriptionEQ(record.Description),
				).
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

			if err != nil {
				return fmt.Errorf(
					"update project: %w",
					err,
				)
			}

			if count != 1 {
				return fmt.Errorf(
					"%w: project changed concurrently",
					ErrConflict,
				)
			}

			updated, err := txClient.Project.
				Query().
				Where(
					project.IDEQ(projectID),
					project.WorkspaceIDEQ(workspaceID),
				).
				Only(ctx)
			if err != nil {
				return fmt.Errorf(
					"query updated project: %w",
					err,
				)
			}

			auditService := audit.NewService(txClient)

			err = auditService.Record(ctx, audit.Event{
				WorkspaceID:  workspaceID,
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      userID,
				Action:       audit.ActionProjectUpdated,
				ResourceType: audit.ResourceProject,
				ResourceID:   projectID,
				Outcome:      auditevent.OutcomeSuccess,
			})
			if err != nil {
				return fmt.Errorf(
					"audit project update: %w",
					err,
				)
			}

			result = UpdateResult{
				Project: toSummary(updated),
				Changed: true,
			}

			return nil
		},
	)
	if err != nil {
		return UpdateResult{}, err
	}

	if result.Changed {
		slog.InfoContext(
			ctx,
			"project updated",
			"project_id", projectID.String(),
			"workspace_id", workspaceID.String(),
			"actor_id", userID.String(),
		)
	}

	return result, nil
}
