package workspaces

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

var ErrAccessDenied = errors.New("workspace access denied")

func (s *Service) RequireRole(
	ctx context.Context,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	allowedRoles ...workspacemembership.Role,
) error {
	if userID == uuid.Nil ||
		workspaceID == uuid.Nil ||
		len(allowedRoles) == 0 {
		return ErrAccessDenied
	}

	membership, err := s.client.WorkspaceMembership.
		Query().
		Where(
			workspacemembership.UserIDEQ(userID),
			workspacemembership.WorkspaceIDEQ(workspaceID),
		).
		Only(ctx)

	if ent.IsNotFound(err) {
		return ErrAccessDenied
	}

	if err != nil {
		return fmt.Errorf(
			"query workspace membership: %w",
			err,
		)
	}

	if !slices.Contains(allowedRoles, membership.Role) {
		return ErrAccessDenied
	}

	return nil
}
