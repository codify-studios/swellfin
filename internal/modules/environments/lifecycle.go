package environments

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

func (s *Service) Archive(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
) (LifecycleResult, error) {
	return s.setArchived(
		ctx,
		userID,
		workspaceID,
		projectID,
		environmentID,
		true,
	)
}

func (s *Service) Restore(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
) (LifecycleResult, error) {
	return s.setArchived(
		ctx,
		userID,
		workspaceID,
		projectID,
		environmentID,
		false,
	)
}

func (s *Service) setArchived(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
	archived bool,
) (LifecycleResult, error) {
	if environmentID == uuid.Nil {
		return LifecycleResult{}, ErrInvalidInput
	}

	action := audit.ActionEnvironmentRestored

	if archived {
		action = audit.ActionEnvironmentArchived
	}

	var result LifecycleResult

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
			record, err := findEnvironmentForMutation(
				ctx,
				txClient,
				projectID,
				environmentID,
			)
			if err != nil {
				return err
			}

			currentlyArchived := record.ArchivedAt != nil

			if currentlyArchived == archived {
				result = LifecycleResult{
					Environment: toSummary(
						workspaceID,
						record,
					),
					Changed: false,
				}

				return nil
			}

			mutation := txClient.Environment.
				UpdateOne(record)

			if archived {
				mutation.SetArchivedAt(
					time.Now().UTC(),
				)
			} else {
				mutation.ClearArchivedAt()
			}

			updated, err := mutation.Save(ctx)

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
					"update environment lifecycle: %w",
					err,
				)
			}

			err = recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				environmentID,
				action,
			)
			if err != nil {
				return err
			}

			result = LifecycleResult{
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
		return LifecycleResult{}, err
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
