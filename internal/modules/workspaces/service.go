package workspaces

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

type Service struct {
	client *ent.Client
}

func NewService(client *ent.Client) *Service {
	return &Service{
		client: client,
	}
}

func (s *Service) ListForUser(
	ctx context.Context,
	userID uuid.UUID,
) ([]Summary, error) {
	memberships, err := s.client.WorkspaceMembership.
		Query().
		Where(workspacemembership.UserIDEQ(userID)).
		WithWorkspace().
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query workspace memberships: %w", err)
	}

	result := make([]Summary, 0, len(memberships))

	for _, membership := range memberships {
		ws := membership.Edges.Workspace

		if ws == nil {
			return nil, fmt.Errorf(
				"workspace missing for membership %s",
				membership.ID,
			)
		}

		result = append(result, Summary{
			ID:   ws.ID.String(),
			Name: ws.Name,
			Slug: ws.Slug,
			Role: string(membership.Role),
		})
	}

	slices.SortFunc(result, func(a, b Summary) int {
		return strings.Compare(a.Slug, b.Slug)
	})

	return result, nil
}
