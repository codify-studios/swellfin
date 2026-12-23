package projects

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) Archive(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
) (LifecycleResult, error) {
	return s.setArchived(
		ctx,
		userID,
		workspaceID,
		projectID,
		true,
	)
}

func (s *Service) Restore(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
) (LifecycleResult, error) {
	return s.setArchived(
		ctx,
		userID,
		workspaceID,
		projectID,
		false,
	)
}

func (s *Service) setArchived(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	archived bool,
) (LifecycleResult, error) {
	if workspaceID == uuid.Nil || projectID == uuid.Nil {
		return LifecycleResult{}, ErrInvalidInput
	}

	action := audit.ActionProjectRestored
	logMessage := "project restored"

	if archived {
		action = audit.ActionProjectArchived
		logMessage = "project archived"
	}

	var result LifecycleResult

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
					"query project for lifecycle operation: %w",
					err,
				)
			}

			currentlyArchived := record.ArchivedAt != nil

			if currentlyArchived == archived {
				result = LifecycleResult{
					Project: toSummary(record),
					Changed: false,
				}

				return nil
			}

			mutation := txClient.Project.
				Update().
				Where(
					project.IDEQ(projectID),
					project.WorkspaceIDEQ(workspaceID),
					project.UpdatedAtEQ(record.UpdatedAt),
				)

			if archived {
				mutation.
					Where(project.ArchivedAtIsNil()).
					SetArchivedAt(time.Now().UTC())
			} else {
				mutation.
					Where(project.ArchivedAtEQ(*record.ArchivedAt)).
					ClearArchivedAt()
			}

			count, err := mutation.Save(ctx)

			if ent.IsConstraintError(err) {
				return fmt.Errorf(
					"%w: database constraint violated",
					ErrConflict,
				)
			}

			if err != nil {
				return fmt.Errorf(
					"update project lifecycle: %w",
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
					"query project after lifecycle operation: %w",
					err,
				)
			}

			auditService := audit.NewService(txClient)

			err = auditService.Record(ctx, audit.Event{
				WorkspaceID:  workspaceID,
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      userID,
				Action:       action,
				ResourceType: audit.ResourceProject,
				ResourceID:   projectID,
				Outcome:      auditevent.OutcomeSuccess,
			})
			if err != nil {
				return fmt.Errorf(
					"audit project lifecycle operation: %w",
					err,
				)
			}

			result = LifecycleResult{
				Project: toSummary(updated),
				Changed: true,
			}

			return nil
		},
	)
	if err != nil {
		return LifecycleResult{}, err
	}

	if result.Changed {
		slog.InfoContext(
			ctx,
			logMessage,
			"project_id", projectID.String(),
			"workspace_id", workspaceID.String(),
			"actor_id", userID.String(),
		)
	}

	return result, nil
}
