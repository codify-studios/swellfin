package agents

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentcredential"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/agentenrollmenttoken"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/deploymenttarget"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/user"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspace"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/security/agentpki"
)

type agentFixture struct {
	ctx                context.Context
	store              *database.Store
	service            *Service
	authority          *agentpki.Authority
	workspaceID        uuid.UUID
	foreignWorkspaceID uuid.UUID
	targetID           uuid.UUID
	foreignTargetID    uuid.UUID
	archivedTargetID   uuid.UUID
	ownerID            uuid.UUID
	adminID            uuid.UUID
	memberID           uuid.UUID
	viewerID           uuid.UUID
	outsiderID         uuid.UUID
}

func newAgentFixture(t *testing.T) agentFixture {
	t.Helper()

	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("agent tests require swellfin_test database")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		90*time.Second,
	)
	t.Cleanup(cancel)

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	var databaseName string

	err = store.SQLDB().
		QueryRowContext(ctx, "SELECT current_database()").
		Scan(&databaseName)
	if err != nil {
		t.Fatal(err)
	}

	if databaseName != "swellfin_test" {
		t.Fatal("connected database is not swellfin_test")
	}

	authority, err := agentpki.GenerateAuthority()
	if err != nil {
		t.Fatal(err)
	}

	f := agentFixture{
		ctx:                ctx,
		store:              store,
		service:            NewService(store.Client, authority),
		authority:          authority,
		workspaceID:        uuid.New(),
		foreignWorkspaceID: uuid.New(),
		targetID:           uuid.New(),
		foreignTargetID:    uuid.New(),
		archivedTargetID:   uuid.New(),
		ownerID:            uuid.New(),
		adminID:            uuid.New(),
		memberID:           uuid.New(),
		viewerID:           uuid.New(),
		outsiderID:         uuid.New(),
	}

	t.Cleanup(func() {
		cleanupAgentFixture(t, f)
	})

	hash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	err = database.WithTx(
		ctx,
		store.Client,
		func(client *ent.Client) error {
			for _, id := range []uuid.UUID{
				f.ownerID,
				f.adminID,
				f.memberID,
				f.viewerID,
				f.outsiderID,
			} {
				_, err := client.User.
					Create().
					SetID(id).
					SetEmail(id.String() + "@example.com").
					SetDisplayName("Agent Integration Test").
					SetPasswordHash(hash).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			for _, id := range []uuid.UUID{
				f.workspaceID,
				f.foreignWorkspaceID,
			} {
				_, err := client.Workspace.
					Create().
					SetID(id).
					SetName("Agent Integration Test").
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
					f.ownerID,
					f.workspaceID,
					workspacemembership.RoleOwner,
				},
				{
					f.adminID,
					f.workspaceID,
					workspacemembership.RoleAdmin,
				},
				{
					f.memberID,
					f.workspaceID,
					workspacemembership.RoleMember,
				},
				{
					f.viewerID,
					f.workspaceID,
					workspacemembership.RoleViewer,
				},
				{
					f.outsiderID,
					f.foreignWorkspaceID,
					workspacemembership.RoleOwner,
				},
				{
					f.ownerID,
					f.foreignWorkspaceID,
					workspacemembership.RoleAdmin,
				},
			}

			for _, membership := range memberships {
				_, err := client.WorkspaceMembership.
					Create().
					SetUserID(membership.userID).
					SetWorkspaceID(membership.workspaceID).
					SetRole(membership.role).
					Save(ctx)
				if err != nil {
					return err
				}
			}

			targets := []struct {
				id          uuid.UUID
				workspaceID uuid.UUID
				provider    deploymenttarget.Provider
				archived    bool
			}{
				{
					id:          f.targetID,
					workspaceID: f.workspaceID,
					provider:    deploymenttarget.ProviderDocker,
				},
				{
					id:          f.foreignTargetID,
					workspaceID: f.foreignWorkspaceID,
					provider:    deploymenttarget.ProviderPodman,
				},
				{
					id:          f.archivedTargetID,
					workspaceID: f.workspaceID,
					provider:    deploymenttarget.ProviderDocker,
					archived:    true,
				},
			}

			for _, target := range targets {
				builder := client.DeploymentTarget.
					Create().
					SetID(target.id).
					SetWorkspaceID(target.workspaceID).
					SetName("Agent Integration Target").
					SetSlug("test-" + target.id.String()).
					SetProvider(target.provider)

				if target.archived {
					builder.SetArchivedAt(time.Now().UTC())
				}

				if _, err := builder.Save(ctx); err != nil {
					return err
				}
			}

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return f
}

func cleanupAgentFixture(
	t *testing.T,
	f agentFixture,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	client := f.store.Client

	workspaceIDs := []uuid.UUID{
		f.workspaceID,
		f.foreignWorkspaceID,
	}

	userIDs := []uuid.UUID{
		f.ownerID,
		f.adminID,
		f.memberID,
		f.viewerID,
		f.outsiderID,
	}

	targetScope := deploymenttarget.WorkspaceIDIn(
		workspaceIDs...,
	)

	agentScope := agent.HasTargetWith(targetScope)

	operations := []struct {
		name string
		run  func(context.Context) (int, error)
	}{
		{
			name: "agent credentials",
			run: client.AgentCredential.
				Delete().
				Where(
					agentcredential.HasAgentWith(agentScope),
				).
				Exec,
		},
		{
			name: "agents",
			run: client.Agent.
				Delete().
				Where(agentScope).
				Exec,
		},
		{
			name: "enrollment tokens",
			run: client.AgentEnrollmentToken.
				Delete().
				Where(
					agentenrollmenttoken.HasTargetWith(
						targetScope,
					),
				).
				Exec,
		},
		{
			name: "deployment targets",
			run: client.DeploymentTarget.
				Delete().
				Where(targetScope).
				Exec,
		},
		{
			name: "audit events",
			run: client.AuditEvent.
				Delete().
				Where(
					auditevent.WorkspaceIDIn(workspaceIDs...),
				).
				Exec,
		},
		{
			name: "memberships",
			run: client.WorkspaceMembership.
				Delete().
				Where(
					workspacemembership.WorkspaceIDIn(
						workspaceIDs...,
					),
				).
				Exec,
		},
		{
			name: "workspaces",
			run: client.Workspace.
				Delete().
				Where(workspace.IDIn(workspaceIDs...)).
				Exec,
		},
		{
			name: "users",
			run: client.User.
				Delete().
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

func TestAgentFixture(t *testing.T) {
	_ = newAgentFixture(t)
}
