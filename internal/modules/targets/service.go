package targets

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
	"github.com/codify-studios/swellfin/internal/platform/database/ent/deploymenttarget"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

var (
	ErrInvalidInput = errors.New("invalid deployment target input")
	ErrConflict     = errors.New("deployment target conflict")
	ErrNotFound     = errors.New("deployment target not found")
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
	return s.listByArchivalState(ctx, userID, workspaceID, false)
}

func (s *Service) ListArchived(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
) ([]Summary, error) {
	return s.listByArchivalState(ctx, userID, workspaceID, true)
}

func (s *Service) listByArchivalState(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	archived bool,
) ([]Summary, error) {
	if err := s.authorizeRead(ctx, userID, workspaceID); err != nil {
		return nil, err
	}

	query := s.client.DeploymentTarget.
		Query().
		Where(deploymenttarget.WorkspaceIDEQ(workspaceID))

	if archived {
		query.Where(deploymenttarget.ArchivedAtNotNil())
	} else {
		query.Where(deploymenttarget.ArchivedAtIsNil())
	}

	records, err := query.
		Order(deploymenttarget.BySlug()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query deployment targets: %w", err)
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
	targetID uuid.UUID,
) (Summary, error) {
	if targetID == uuid.Nil {
		return Summary{}, ErrInvalidInput
	}

	if err := s.authorizeRead(ctx, userID, workspaceID); err != nil {
		return Summary{}, err
	}

	record, err := findTarget(ctx, s.client, workspaceID, targetID, false)
	if err != nil {
		return Summary{}, err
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

	err := s.withMutation(
		ctx,
		userID,
		workspaceID,
		func(txClient *ent.Client) error {
			validated, err := validateCreateInput(input)
			if err != nil {
				return err
			}

			record, err := txClient.DeploymentTarget.
				Create().
				SetWorkspaceID(workspaceID).
				SetName(validated.Name).
				SetSlug(validated.Slug).
				SetDescription(validated.Description).
				SetProvider(deploymenttarget.Provider(validated.Provider)).
				Save(ctx)
			if database.IsConstraintError(err) {
				return fmt.Errorf("%w: database constraint violated", ErrConflict)
			}
			if err != nil {
				return fmt.Errorf("create deployment target: %w", err)
			}

			if err := recordAudit(
				ctx,
				txClient,
				workspaceID,
				userID,
				record.ID,
				audit.ActionTargetCreated,
			); err != nil {
				return err
			}

			result = toSummary(record)

			return nil
		},
	)
	if err != nil {
		return Summary{}, err
	}

	logMutation(ctx, audit.ActionTargetCreated, workspaceID, result.ID, userID)

	return result, nil
}

func (s *Service) authorizeRead(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
) error {
	if userID == uuid.Nil || workspaceID == uuid.Nil {
		return ErrInvalidInput
	}

	return s.workspaces.RequireRole(
		ctx,
		userID,
		workspaceID,
		workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin,
		workspacemembership.RoleMember,
		workspacemembership.RoleViewer,
	)
}

func (s *Service) withMutation(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	fn func(*ent.Client) error,
) error {
	if userID == uuid.Nil || workspaceID == uuid.Nil {
		return ErrInvalidInput
	}

	return database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			if err := workspaces.NewService(txClient).RequireRole(
				ctx,
				userID,
				workspaceID,
				workspacemembership.RoleOwner,
				workspacemembership.RoleAdmin,
			); err != nil {
				return err
			}

			return fn(txClient)
		},
	)
}

func findTarget(
	ctx context.Context,
	client *ent.Client,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	lock bool,
) (*ent.DeploymentTarget, error) {
	query := client.DeploymentTarget.
		Query().
		Where(
			deploymenttarget.IDEQ(targetID),
			deploymenttarget.WorkspaceIDEQ(workspaceID),
		)

	if lock {
		query = query.ForUpdate()
	}

	record, err := query.Only(ctx)

	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("query deployment target: %w", err)
	}

	return record, nil
}

func recordAudit(
	ctx context.Context,
	client *ent.Client,
	workspaceID uuid.UUID,
	userID uuid.UUID,
	targetID uuid.UUID,
	action audit.Action,
) error {
	err := audit.NewService(client).Record(ctx, audit.Event{
		WorkspaceID:  workspaceID,
		ActorType:    auditevent.ActorTypeUser,
		ActorID:      userID,
		Action:       action,
		ResourceType: audit.ResourceTarget,
		ResourceID:   targetID,
		Outcome:      auditevent.OutcomeSuccess,
	})
	if err != nil {
		return fmt.Errorf("audit deployment target mutation: %w", err)
	}

	return nil
}

func logMutation(
	ctx context.Context,
	action audit.Action,
	workspaceID uuid.UUID,
	targetID string,
	userID uuid.UUID,
) {
	slog.InfoContext(
		ctx,
		"deployment target mutation committed",
		"action", string(action),
		"workspace_id", workspaceID.String(),
		"deployment_target_id", targetID,
		"actor_id", userID.String(),
	)
}

func toSummary(record *ent.DeploymentTarget) Summary {
	return Summary{
		ID:          record.ID.String(),
		WorkspaceID: record.WorkspaceID.String(),
		Name:        record.Name,
		Slug:        record.Slug,
		Description: record.Description,
		Provider:    Provider(record.Provider),
		CreatedAt:   record.CreatedAt,
		UpdatedAt:   record.UpdatedAt,
		ArchivedAt:  record.ArchivedAt,
	}
}
