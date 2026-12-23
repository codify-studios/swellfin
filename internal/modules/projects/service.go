package projects

import (
	"context"
	"errors"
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

var (
	ErrInvalidInput = errors.New("invalid project input")
	ErrConflict     = errors.New("project conflict")
	ErrNotFound     = errors.New("project not found")
)

type Service struct {
	client     *ent.Client
	workspaces *workspaces.Service
}

func NewService(
	client *ent.Client,
	workspaceService *workspaces.Service,
) *Service {
	return &Service{
		client:     client,
		workspaces: workspaceService,
	}
}

func (s *Service) List(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
) ([]Summary, error) {
	return s.listByArchivalState(
		ctx,
		userID,
		workspaceID,
		false,
	)
}

func (s *Service) ListArchived(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
) ([]Summary, error) {
	return s.listByArchivalState(
		ctx,
		userID,
		workspaceID,
		true,
	)
}

func (s *Service) listByArchivalState(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	archived bool,
) ([]Summary, error) {
	err := s.workspaces.RequireRole(
		ctx,
		userID,
		workspaceID,
		workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin,
		workspacemembership.RoleMember,
		workspacemembership.RoleViewer,
	)
	if err != nil {
		return nil, err
	}

	query := s.client.Project.
		Query().
		Where(project.WorkspaceIDEQ(workspaceID))

	if archived {
		query.Where(project.ArchivedAtNotNil())
	} else {
		query.Where(project.ArchivedAtIsNil())
	}

	records, err := query.
		Order(project.BySlug()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf(
			"query projects: %w",
			err,
		)
	}

	result := make([]Summary, 0, len(records))

	for _, record := range records {
		result = append(result, toSummary(record))
	}

	return result, nil
}

func (s *Service) Get(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
) (Summary, error) {
	if workspaceID == uuid.Nil || projectID == uuid.Nil {
		return Summary{}, ErrInvalidInput
	}

	err := s.workspaces.RequireRole(
		ctx,
		userID,
		workspaceID,
		workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin,
		workspacemembership.RoleMember,
		workspacemembership.RoleViewer,
	)
	if err != nil {
		return Summary{}, err
	}

	record, err := s.client.Project.
		Query().
		Where(
			project.IDEQ(projectID),
			project.WorkspaceIDEQ(workspaceID),
		).
		Only(ctx)

	if ent.IsNotFound(err) {
		return Summary{}, ErrNotFound
	}

	if err != nil {
		return Summary{}, fmt.Errorf(
			"query project: %w",
			err,
		)
	}

	return toSummary(record), nil
}

func (s *Service) Create(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	input CreateInput,
) (Summary, error) {
	var result Summary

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

			validated, err := validateCreateInput(input)
			if err != nil {
				return err
			}

			record, err := txClient.Project.Create().
				SetWorkspaceID(workspaceID).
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
					"create project: %w",
					err,
				)
			}

			auditService := audit.NewService(txClient)

			err = auditService.Record(ctx, audit.Event{
				WorkspaceID:  workspaceID,
				ActorType:    auditevent.ActorTypeUser,
				ActorID:      userID,
				Action:       audit.ActionProjectCreated,
				ResourceType: audit.ResourceProject,
				ResourceID:   record.ID,
				Outcome:      auditevent.OutcomeSuccess,
			})
			if err != nil {
				return fmt.Errorf(
					"audit project creation: %w",
					err,
				)
			}

			result = toSummary(record)

			return nil
		},
	)
	if err != nil {
		return Summary{}, err
	}

	slog.InfoContext(
		ctx,
		"project created",
		"project_id", result.ID,
		"workspace_id", workspaceID.String(),
		"actor_id", userID.String(),
	)

	return result, nil
}

func toSummary(record *ent.Project) Summary {
	return Summary{
		ID:          record.ID.String(),
		WorkspaceID: record.WorkspaceID.String(),
		Name:        record.Name,
		Slug:        record.Slug,
		Description: record.Description,
		CreatedAt:   record.CreatedAt,
		UpdatedAt:   record.UpdatedAt,
		ArchivedAt:  record.ArchivedAt,
	}
}
