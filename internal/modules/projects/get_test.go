package projects

import (
	"context"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectGet(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("project tests require swellfin_test database")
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

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	hash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	fixture := newProjectFixture(
		t,
		ctx,
		store.Client,
		hash,
	)

	primary, err := fixture.service.Create(
		ctx,
		fixture.ownerID,
		fixture.workspaceID,
		CreateInput{
			Name:        "Primary Application",
			Slug:        "primary-application",
			Description: "Primary workspace project",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	secondary, err := fixture.service.Create(
		ctx,
		fixture.outsiderID,
		fixture.otherWorkspaceID,
		CreateInput{
			Name:        "Secondary Application",
			Slug:        "secondary-application",
			Description: "Secondary workspace project",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	primaryID, err := uuid.Parse(primary.ID)
	if err != nil {
		t.Fatal(err)
	}

	secondaryID, err := uuid.Parse(secondary.ID)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("returns project metadata for all workspace roles", func(t *testing.T) {
		readers := []struct {
			name   string
			userID uuid.UUID
		}{
			{"owner", fixture.ownerID},
			{"admin", fixture.adminID},
			{"member", fixture.memberID},
			{"viewer", fixture.viewerID},
		}

		for _, reader := range readers {
			t.Run(reader.name, func(t *testing.T) {
				result, err := fixture.service.Get(
					ctx,
					reader.userID,
					fixture.workspaceID,
					primaryID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if result.ID != primary.ID ||
					result.WorkspaceID != primary.WorkspaceID ||
					result.Name != primary.Name ||
					result.Slug != primary.Slug ||
					result.Description != primary.Description {

					t.Errorf(
						"unexpected project metadata: %+v",
						result,
					)
				}

				if result.CreatedAt.IsZero() ||
					result.UpdatedAt.IsZero() {

					t.Error("project timestamps are missing")
				}
			})
		}
	})

	t.Run("returns project from another authorized workspace", func(t *testing.T) {
		result, err := fixture.service.Get(
			ctx,
			fixture.outsiderID,
			fixture.otherWorkspaceID,
			secondaryID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if result.ID != secondary.ID ||
			result.WorkspaceID != secondary.WorkspaceID {

			t.Errorf("unexpected project: %+v", result)
		}
	})

	t.Run("matches authoritative project timestamps", func(t *testing.T) {
		record, err := store.Client.Project.Get(
			ctx,
			primaryID,
		)
		if err != nil {
			t.Fatal(err)
		}

		result, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			primaryID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !result.CreatedAt.Equal(record.CreatedAt) ||
			!result.UpdatedAt.Equal(record.UpdatedAt) {

			t.Error("project timestamps do not match persisted values")
		}
	})

	t.Run("rejects inaccessible and invalid projects", func(t *testing.T) {
		missingID := uuid.New()

		tests := []struct {
			name        string
			userID      uuid.UUID
			workspaceID uuid.UUID
			projectID   uuid.UUID
			want        error
		}{
			{
				name:        "missing project",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   missingID,
				want:        ErrNotFound,
			},
			{
				name:        "foreign project in authorized workspace",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   secondaryID,
				want:        ErrNotFound,
			},
			{
				name:        "reverse workspace mismatch",
				userID:      fixture.outsiderID,
				workspaceID: fixture.otherWorkspaceID,
				projectID:   primaryID,
				want:        ErrNotFound,
			},
			{
				name:        "unauthorized workspace",
				userID:      fixture.ownerID,
				workspaceID: fixture.otherWorkspaceID,
				projectID:   secondaryID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "missing project in unauthorized workspace",
				userID:      fixture.ownerID,
				workspaceID: fixture.otherWorkspaceID,
				projectID:   missingID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "outsider",
				userID:      fixture.outsiderID,
				workspaceID: fixture.workspaceID,
				projectID:   primaryID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "missing user ID",
				userID:      uuid.Nil,
				workspaceID: fixture.workspaceID,
				projectID:   primaryID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "missing workspace ID",
				userID:      fixture.ownerID,
				workspaceID: uuid.Nil,
				projectID:   primaryID,
				want:        ErrInvalidInput,
			},
			{
				name:        "missing project ID",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   uuid.Nil,
				want:        ErrInvalidInput,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				result, err := fixture.service.Get(
					ctx,
					test.userID,
					test.workspaceID,
					test.projectID,
				)

				if !errors.Is(err, test.want) {
					t.Fatalf(
						"expected %v, got %v",
						test.want,
						err,
					)
				}

				if result != (Summary{}) {
					t.Errorf(
						"unexpected project data: %+v",
						result,
					)
				}
			})
		}
	})

	t.Run("rejects access after membership revocation", func(t *testing.T) {
		count, err := store.Client.WorkspaceMembership.
			Delete().
			Where(
				workspacemembership.UserIDEQ(fixture.viewerID),
				workspacemembership.WorkspaceIDEQ(fixture.workspaceID),
			).
			Exec(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 1 {
			t.Fatalf("expected one removed membership, got %d", count)
		}

		result, err := fixture.service.Get(
			ctx,
			fixture.viewerID,
			fixture.workspaceID,
			primaryID,
		)

		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}

		if result != (Summary{}) {
			t.Error("project data returned after membership revocation")
		}
	})

	t.Run("does not create audit events for project reads", func(t *testing.T) {
		for _, projectID := range []uuid.UUID{
			primaryID,
			secondaryID,
		} {
			events, err := store.Client.AuditEvent.
				Query().
				Where(auditevent.ResourceIDEQ(projectID)).
				All(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if len(events) != 1 {
				t.Fatalf(
					"expected only creation audit event, got %d",
					len(events),
				)
			}

			if events[0].Action != "project.created" {
				t.Errorf(
					"unexpected audit action: %s",
					events[0].Action,
				)
			}
		}
	})
}
