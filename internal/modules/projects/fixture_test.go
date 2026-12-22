package projects

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/user"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
)

type projectFixture struct {
	service          *Service
	workspaceID      uuid.UUID
	otherWorkspaceID uuid.UUID
	ownerID          uuid.UUID
	adminID          uuid.UUID
	memberID         uuid.UUID
	viewerID         uuid.UUID
	outsiderID       uuid.UUID
}

func newProjectFixture(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	hash string,
) projectFixture {
	t.Helper()

	fixture := projectFixture{
		service: NewService(
			client,
			workspaces.NewService(client),
		),
		workspaceID:      uuid.New(),
		otherWorkspaceID: uuid.New(),
		ownerID:          uuid.New(),
		adminID:          uuid.New(),
		memberID:         uuid.New(),
		viewerID:         uuid.New(),
		outsiderID:       uuid.New(),
	}

	t.Cleanup(func() {
		cleanupProjectFixture(t, client, fixture)
	})

	err := database.WithTx(
		ctx,
		client,
		func(txClient *ent.Client) error {
			users := []struct {
				id   uuid.UUID
				name string
			}{
				{fixture.ownerID, "owner"},
				{fixture.adminID, "admin"},
				{fixture.memberID, "member"},
				{fixture.viewerID, "viewer"},
				{fixture.outsiderID, "outsider"},
			}

			for _, account := range users {
				_, err := txClient.User.Create().
					SetID(account.id).
					SetEmail(
						account.name + "-" +
							account.id.String() + "@example.com",
					).
					SetDisplayName(account.name).
					SetPasswordHash(hash).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			workspaceIDs := []uuid.UUID{
				fixture.workspaceID,
				fixture.otherWorkspaceID,
			}

			for _, id := range workspaceIDs {
				_, err := txClient.Workspace.Create().
					SetID(id).
					SetName("Integration Test").
					SetSlug("test-" + id.String()).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			memberships := []struct {
				userID      uuid.UUID
				workspaceID uuid.UUID
				role        workspacemembership.Role
			}{
				{
					fixture.ownerID,
					fixture.workspaceID,
					workspacemembership.RoleOwner,
				},
				{
					fixture.adminID,
					fixture.workspaceID,
					workspacemembership.RoleAdmin,
				},
				{
					fixture.memberID,
					fixture.workspaceID,
					workspacemembership.RoleMember,
				},
				{
					fixture.viewerID,
					fixture.workspaceID,
					workspacemembership.RoleViewer,
				},
				{
					fixture.outsiderID,
					fixture.otherWorkspaceID,
					workspacemembership.RoleOwner,
				},
			}

			for _, membership := range memberships {
				_, err := txClient.WorkspaceMembership.
					Create().
					SetUserID(membership.userID).
					SetWorkspaceID(membership.workspaceID).
					SetRole(membership.role).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return fixture
}

func cleanupProjectFixture(
	t *testing.T,
	client *ent.Client,
	fixture projectFixture,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	workspaceIDs := []uuid.UUID{
		fixture.workspaceID,
		fixture.otherWorkspaceID,
	}

	userIDs := []uuid.UUID{
		fixture.ownerID,
		fixture.adminID,
		fixture.memberID,
		fixture.viewerID,
		fixture.outsiderID,
	}

	operations := []struct {
		name string
		run  func(context.Context) (int, error)
	}{
		{
			name: "audit events",
			run: client.AuditEvent.Delete().
				Where(auditevent.WorkspaceIDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "projects",
			run: client.Project.Delete().
				Where(project.WorkspaceIDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "memberships",
			run: client.WorkspaceMembership.Delete().
				Where(
					workspacemembership.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "workspaces",
			run: client.Workspace.Delete().
				Where(workspace.IDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "users",
			run: client.User.Delete().
				Where(user.IDIn(userIDs...)).
				Exec,
		},
	}

	for _, operation := range operations {
		if _, err := operation.run(ctx); err != nil {
			t.Errorf(
				"cleanup %s failed: %v",
				operation.name,
				err,
			)
		}
	}
}
