package agents

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/deploymenttarget"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

type Service struct {
	client    *ent.Client
	authority *agentpki.Authority
	now       func() time.Time
}

func NewService(
	client *ent.Client,
	authority *agentpki.Authority,
) *Service {
	return &Service{
		client:    client,
		authority: authority,
		now:       time.Now,
	}
}

func (s *Service) withTargetMutation(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
	fn func(*ent.Client, *ent.DeploymentTarget) error,
) error {
	if s == nil || s.client == nil || s.authority == nil {
		return ErrUnavailable
	}

	if userID == uuid.Nil ||
		workspaceID == uuid.Nil ||
		targetID == uuid.Nil ||
		fn == nil {
		return ErrInvalidInput
	}

	err := database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			if err := requireAdmin(
				ctx,
				txClient,
				userID,
				workspaceID,
				false,
			); err != nil {
				return err
			}

			target, err := lockTarget(
				ctx,
				txClient,
				workspaceID,
				targetID,
			)
			if err != nil {
				return err
			}

			if err := requireAdmin(
				ctx,
				txClient,
				userID,
				workspaceID,
				true,
			); err != nil {
				return err
			}

			if target.ArchivedAt != nil {
				return ErrTargetArchived
			}

			return fn(txClient, target)
		},
	)

	return sanitizeError(err)
}

func requireAdmin(
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	lock bool,
) error {
	if userID == uuid.Nil || workspaceID == uuid.Nil {
		return ErrAccessDenied
	}

	query := client.WorkspaceMembership.
		Query().
		Where(
			workspacemembership.UserIDEQ(userID),
			workspacemembership.WorkspaceIDEQ(workspaceID),
		)

	if lock {
		query = query.ForUpdate()
	}

	membership, err := query.Only(ctx)

	if ent.IsNotFound(err) {
		return ErrAccessDenied
	}

	if err != nil {
		return ErrUnavailable
	}

	switch membership.Role {
	case workspacemembership.RoleOwner,
		workspacemembership.RoleAdmin:
		return nil

	default:
		return ErrAccessDenied
	}
}

func lockTarget(
	ctx context.Context,
	client *ent.Client,
	workspaceID uuid.UUID,
	targetID uuid.UUID,
) (*ent.DeploymentTarget, error) {
	target, err := client.DeploymentTarget.
		Query().
		Where(
			deploymenttarget.IDEQ(targetID),
			deploymenttarget.WorkspaceIDEQ(workspaceID),
		).
		ForUpdate().
		Only(ctx)

	if ent.IsNotFound(err) {
		return nil, ErrTargetNotFound
	}

	if err != nil {
		return nil, ErrUnavailable
	}

	return target, nil
}

func sanitizeError(err error) error {
	switch err {
	case nil,
		ErrInvalidInput,
		ErrAccessDenied,
		ErrTargetNotFound,
		ErrTargetArchived,
		ErrAgentNotFound,
		ErrAgentAlreadyEnrolled,
		ErrAgentRevoked,
		ErrInvalidEnrollmentToken,
		ErrInvalidCredential,
		ErrInvalidSession,
		ErrCredentialRotationPending,
		ErrUnavailable,
		context.Canceled,
		context.DeadlineExceeded:
		return err

	default:
		return ErrUnavailable
	}
}
