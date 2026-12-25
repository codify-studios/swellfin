package secrets

import (
	"context"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

type accessMode uint8

const (
	readAccess accessMode = iota
	writeAccess
	ownerWriteAccess
)

func (s *Service) withScope(
	ctx context.Context,
	userID uuid.UUID,
	scope Scope,
	mode accessMode,
	fn func(*ent.Client) error,
) error {
	if userID == uuid.Nil {
		return ErrInvalidInput
	}

	if err := validateScope(scope); err != nil {
		return err
	}

	switch mode {
	case readAccess, writeAccess, ownerWriteAccess:
	default:
		return ErrInvalidInput
	}

	if s == nil || s.client == nil {
		return ErrInternal
	}

	err := database.WithTx(
		ctx,
		s.client,
		func(txClient *ent.Client) error {
			if err := authorizeScope(
				ctx,
				txClient,
				userID,
				scope,
				mode,
			); err != nil {
				return err
			}

			return fn(txClient)
		},
	)

	return sanitizeError(err)
}

func authorizeScope(
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	scope Scope,
	mode accessMode,
) error {
	if err := authorizeMembership(
		ctx,
		client,
		userID,
		scope.WorkspaceID,
		mode,
	); err != nil {
		return err
	}

	writing := mode == writeAccess ||
		mode == ownerWriteAccess

	return lockScopeParents(
		ctx,
		client,
		scope,
		writing,
		writing,
	)
}

// lockScopeParents validates and locks the authoritative scope hierarchy.
//
// The lock order is always project, then environment.
// Operational writes require active parents. Administrative
// encryption maintenance may also process archived scopes.
func lockScopeParents(
	ctx context.Context,
	client *ent.Client,
	scope Scope,
	writeLock bool,
	requireActive bool,
) error {
	if err := validateScope(scope); err != nil {
		return err
	}

	if scope.Type() == ScopeWorkspace {
		return nil
	}

	projectQuery := client.Project.
		Query().
		Where(
			project.IDEQ(scope.ProjectID),
			project.WorkspaceIDEQ(scope.WorkspaceID),
		)

	if writeLock {
		projectQuery = projectQuery.ForUpdate()
	} else {
		projectQuery = projectQuery.ForShare()
	}

	projectRecord, err := projectQuery.Only(ctx)

	if ent.IsNotFound(err) {
		return ErrNotFound
	}

	if err != nil {
		return err
	}

	archived := projectRecord.ArchivedAt != nil

	if scope.Type() == ScopeEnvironment {
		environmentQuery := client.Environment.
			Query().
			Where(
				environment.IDEQ(scope.EnvironmentID),
				environment.ProjectIDEQ(projectRecord.ID),
			)

		if writeLock {
			environmentQuery = environmentQuery.ForUpdate()
		} else {
			environmentQuery = environmentQuery.ForShare()
		}

		environmentRecord, err := environmentQuery.Only(ctx)

		if ent.IsNotFound(err) {
			return ErrNotFound
		}

		if err != nil {
			return err
		}

		archived = archived ||
			environmentRecord.ArchivedAt != nil
	}

	if requireActive && archived {
		return ErrConflict
	}

	return nil
}

func authorizeMembership(
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	mode accessMode,
) error {
	membership, err := client.WorkspaceMembership.
		Query().
		Where(
			workspacemembership.UserIDEQ(userID),
			workspacemembership.WorkspaceIDEQ(workspaceID),
		).
		ForShare().
		Only(ctx)

	if ent.IsNotFound(err) {
		return workspaces.ErrAccessDenied
	}

	if err != nil {
		return err
	}

	switch membership.Role {
	case workspacemembership.RoleOwner:
		return nil

	case workspacemembership.RoleAdmin:
		if mode == ownerWriteAccess {
			return workspaces.ErrAccessDenied
		}

		return nil

	default:
		return workspaces.ErrAccessDenied
	}
}
