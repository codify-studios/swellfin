package environments

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/deploymenttarget"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/user"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type environmentFixture struct {
	client         *ent.Client
	service        *Service
	projectService *projects.Service

	workspaceID      uuid.UUID
	otherWorkspaceID uuid.UUID

	projectID      uuid.UUID
	siblingID      uuid.UUID
	otherProjectID uuid.UUID

	ownerID    uuid.UUID
	adminID    uuid.UUID
	memberID   uuid.UUID
	viewerID   uuid.UUID
	outsiderID uuid.UUID
}

func openEnvironmentTest(
	t *testing.T,
) (context.Context, *ent.Client, string) {
	t.Helper()

	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("environment tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		60*time.Second,
	)
	t.Cleanup(cancel)

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		store.Close()
	})

	hash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	return ctx, store.Client, hash
}

func newEnvironmentFixture(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	hash string,
) environmentFixture {
	t.Helper()

	workspaceService := workspaces.NewService(client)

	fixture := environmentFixture{
		client: client,
		service: NewService(
			client,
			workspaceService,
		),
		projectService: projects.NewService(
			client,
			workspaceService,
		),

		workspaceID:      uuid.New(),
		otherWorkspaceID: uuid.New(),

		projectID:      uuid.New(),
		siblingID:      uuid.New(),
		otherProjectID: uuid.New(),

		ownerID:    uuid.New(),
		adminID:    uuid.New(),
		memberID:   uuid.New(),
		viewerID:   uuid.New(),
		outsiderID: uuid.New(),
	}

	t.Cleanup(func() {
		cleanupEnvironmentFixture(t, fixture)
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

			for _, id := range []uuid.UUID{
				fixture.workspaceID,
				fixture.otherWorkspaceID,
			} {
				_, err := txClient.Workspace.Create().
					SetID(id).
					SetName("Environment Integration Test").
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
				{
					fixture.ownerID,
					fixture.otherWorkspaceID,
					workspacemembership.RoleViewer,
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

			testProjects := []struct {
				id          uuid.UUID
				workspaceID uuid.UUID
				slug        string
			}{
				{
					fixture.projectID,
					fixture.workspaceID,
					"primary",
				},
				{
					fixture.siblingID,
					fixture.workspaceID,
					"sibling",
				},
				{
					fixture.otherProjectID,
					fixture.otherWorkspaceID,
					"foreign",
				},
			}

			for _, item := range testProjects {
				_, err := txClient.Project.Create().
					SetID(item.id).
					SetWorkspaceID(item.workspaceID).
					SetName(item.slug).
					SetSlug(item.slug).
					SetDescription("Integration test project").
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

func cleanupEnvironmentFixture(
	t *testing.T,
	fixture environmentFixture,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	client := fixture.client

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
				Where(
					auditevent.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "environments",
			run: client.Environment.Delete().
				Where(
					environment.HasProjectWith(
						project.WorkspaceIDIn(workspaceIDs...),
					),
				).
				Exec,
		},
		{
			name: "deployment targets",
			run: client.DeploymentTarget.Delete().
				Where(
					deploymenttarget.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "projects",
			run: client.Project.Delete().
				Where(
					project.WorkspaceIDIn(workspaceIDs...),
				).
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

func createTestEnvironment(
	t *testing.T,
	ctx context.Context,
	fixture environmentFixture,
	actorID uuid.UUID,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	slug string,
) Summary {
	t.Helper()

	result, err := fixture.service.Create(
		ctx,
		actorID,
		workspaceID,
		projectID,
		CreateInput{
			Name:        slug,
			Slug:        slug,
			Description: "Integration test environment",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func environmentTestID(
	t *testing.T,
	item Summary,
) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(item.ID)
	if err != nil || id == uuid.Nil {
		t.Fatalf("invalid environment ID: %q", item.ID)
	}

	return id
}

func requireEnvironmentAuditCount(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	environmentID uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(environmentID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceEnvironment),
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d environment audit events, got %d",
			expected,
			count,
		)
	}
}

func requireEnvironmentAuditEvent(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	environmentID uuid.UUID,
	workspaceID uuid.UUID,
	actorID uuid.UUID,
	requestID uuid.UUID,
	action audit.Action,
) {
	t.Helper()

	count, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(environmentID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceEnvironment),
			),
			auditevent.WorkspaceIDEQ(workspaceID),
			auditevent.ActorIDEQ(actorID),
			auditevent.ActorTypeEQ(
				auditevent.ActorTypeUser,
			),
			auditevent.ActionEQ(string(action)),
			auditevent.RequestIDEQ(requestID),
			auditevent.OutcomeEQ(
				auditevent.OutcomeSuccess,
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf(
			"expected one correlated %s audit event, got %d",
			action,
			count,
		)
	}
}

func requireEnvironmentState(
	t *testing.T,
	expected Summary,
	actual Summary,
) {
	t.Helper()

	if expected.ID != actual.ID ||
		expected.WorkspaceID != actual.WorkspaceID ||
		expected.ProjectID != actual.ProjectID ||
		expected.Name != actual.Name ||
		expected.Slug != actual.Slug ||
		expected.Description != actual.Description ||
		!expected.CreatedAt.Equal(actual.CreatedAt) ||
		!expected.UpdatedAt.Equal(actual.UpdatedAt) {
		t.Fatalf(
			"unexpected environment state: expected %+v, got %+v",
			expected,
			actual,
		)
	}

	if (expected.DeploymentTargetID == nil) !=
		(actual.DeploymentTargetID == nil) {
		t.Fatal("unexpected deployment target binding")
	}

	if expected.DeploymentTargetID != nil &&
		*expected.DeploymentTargetID != *actual.DeploymentTargetID {
		t.Fatal("unexpected deployment target ID")
	}

	if (expected.ArchivedAt == nil) !=
		(actual.ArchivedAt == nil) {
		t.Fatal("unexpected archival state")
	}

	if expected.ArchivedAt != nil &&
		!expected.ArchivedAt.Equal(*actual.ArchivedAt) {
		t.Fatal("unexpected archival timestamp")
	}
}
