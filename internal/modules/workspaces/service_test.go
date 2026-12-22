package workspaces

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestWorkspaceService(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	tx, err := store.Client.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil {
			t.Errorf("rollback failed: %v", err)
		}
	}()

	client := tx.Client()
	service := NewService(client)

	suffix := uuid.NewString()

	hash, err := security.HashPassword("integration-test-password")
	if err != nil {
		t.Fatal(err)
	}

	createUser := func(name string) *ent.User {
		t.Helper()

		user, err := client.User.Create().
			SetEmail(name + "-" + suffix + "@example.com").
			SetDisplayName(name).
			SetPasswordHash(hash).
			Save(ctx)
		if err != nil {
			t.Fatal(err)
		}

		return user
	}

	createWorkspace := func(name string) *ent.Workspace {
		t.Helper()

		workspace, err := client.Workspace.Create().
			SetName(name).
			SetSlug(name + "-" + suffix).
			Save(ctx)
		if err != nil {
			t.Fatal(err)
		}

		return workspace
	}

	createMembership := func(
		userID uuid.UUID,
		workspaceID uuid.UUID,
		role workspacemembership.Role,
	) {
		t.Helper()

		_, err := client.WorkspaceMembership.Create().
			SetUserID(userID).
			SetWorkspaceID(workspaceID).
			SetRole(role).
			Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}

	alice := createUser("alice")
	bob := createUser("bob")
	charlie := createUser("charlie")

	alpha := createWorkspace("alpha")
	beta := createWorkspace("beta")
	private := createWorkspace("private")

	createMembership(
		alice.ID,
		beta.ID,
		workspacemembership.RoleMember,
	)

	createMembership(
		alice.ID,
		alpha.ID,
		workspacemembership.RoleOwner,
	)

	createMembership(
		bob.ID,
		private.ID,
		workspacemembership.RoleOwner,
	)

	t.Run("returns only assigned workspaces", func(t *testing.T) {
		result, err := service.ListForUser(ctx, alice.ID)
		if err != nil {
			t.Fatal(err)
		}

		expected := []Summary{
			{
				ID:   alpha.ID.String(),
				Name: alpha.Name,
				Slug: alpha.Slug,
				Role: "owner",
			},
			{
				ID:   beta.ID.String(),
				Name: beta.Name,
				Slug: beta.Slug,
				Role: "member",
			},
		}

		if !slices.Equal(result, expected) {
			t.Errorf("expected %+v, got %+v", expected, result)
		}
	})

	t.Run("isolates other users", func(t *testing.T) {
		result, err := service.ListForUser(ctx, bob.ID)
		if err != nil {
			t.Fatal(err)
		}

		expected := []Summary{
			{
				ID:   private.ID.String(),
				Name: private.Name,
				Slug: private.Slug,
				Role: "owner",
			},
		}

		if !slices.Equal(result, expected) {
			t.Errorf("expected %+v, got %+v", expected, result)
		}
	})

	t.Run("returns empty list without memberships", func(t *testing.T) {
		result, err := service.ListForUser(ctx, charlie.ID)
		if err != nil {
			t.Fatal(err)
		}

		if result == nil || len(result) != 0 {
			t.Errorf("expected empty list, got %+v", result)
		}
	})

	t.Run("enforces workspace roles", func(t *testing.T) {
		tests := []struct {
			name        string
			userID      uuid.UUID
			workspaceID uuid.UUID
			allowed     bool
		}{
			{
				name:        "owner is allowed",
				userID:      alice.ID,
				workspaceID: alpha.ID,
				allowed:     true,
			},
			{
				name:        "member is denied",
				userID:      alice.ID,
				workspaceID: beta.ID,
			},
			{
				name:        "other workspace is denied",
				userID:      bob.ID,
				workspaceID: alpha.ID,
			},
			{
				name:        "missing membership is denied",
				userID:      charlie.ID,
				workspaceID: alpha.ID,
			},
			{
				name:        "empty user ID is denied",
				userID:      uuid.Nil,
				workspaceID: alpha.ID,
			},
			{
				name:        "empty workspace ID is denied",
				userID:      alice.ID,
				workspaceID: uuid.Nil,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				err := service.RequireRole(
					ctx,
					test.userID,
					test.workspaceID,
					workspacemembership.RoleOwner,
					workspacemembership.RoleAdmin,
				)

				if test.allowed {
					if err != nil {
						t.Fatalf("expected access, got %v", err)
					}
					return
				}

				if !errors.Is(err, ErrAccessDenied) {
					t.Fatalf("expected access denied, got %v", err)
				}
			})
		}
	})

	t.Run("denies access without allowed roles", func(t *testing.T) {
		err := service.RequireRole(
			ctx,
			alice.ID,
			alpha.ID,
		)

		if !errors.Is(err, ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}
	})
}
