package projects

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectService(t *testing.T) {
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
	defer store.Close()

	hash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("returns empty project list", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		result, err := fixture.service.List(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if result == nil || len(result) != 0 {
			t.Errorf("expected empty list, got %+v", result)
		}
	})

	t.Run("creates projects for authorized roles", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		tests := []struct {
			name   string
			userID uuid.UUID
		}{
			{
				name:   "owner",
				userID: fixture.ownerID,
			},
			{
				name:   "admin",
				userID: fixture.adminID,
			},
			{
				name:   "member",
				userID: fixture.memberID,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				result, err := fixture.service.Create(
					ctx,
					test.userID,
					fixture.workspaceID,
					CreateInput{
						Name:        test.name,
						Slug:        test.name,
						Description: "Integration test project",
					},
				)
				if err != nil {
					t.Fatal(err)
				}

				if result.ID == "" ||
					result.WorkspaceID != fixture.workspaceID.String() ||
					result.Name != test.name ||
					result.Slug != test.name ||
					result.Description != "Integration test project" ||
					result.CreatedAt.IsZero() ||
					result.UpdatedAt.IsZero() {
					t.Errorf("unexpected project: %+v", result)
				}
			})
		}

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
			t.Run("list_"+reader.name, func(t *testing.T) {
				result, err := fixture.service.List(
					ctx,
					reader.userID,
					fixture.workspaceID,
				)
				if err != nil {
					t.Fatal(err)
				}

				slugs := make([]string, 0, len(result))

				for _, item := range result {
					slugs = append(slugs, item.Slug)
				}

				expected := []string{
					"admin",
					"member",
					"owner",
				}

				if !slices.Equal(slugs, expected) {
					t.Errorf(
						"expected %v, got %v",
						expected,
						slugs,
					)
				}
			})
		}
	})

	t.Run("denies unauthorized creation", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		users := []struct {
			name   string
			userID uuid.UUID
		}{
			{"viewer", fixture.viewerID},
			{"outsider", fixture.outsiderID},
		}

		for _, user := range users {
			t.Run(user.name, func(t *testing.T) {
				_, err := fixture.service.Create(
					ctx,
					user.userID,
					fixture.workspaceID,
					CreateInput{
						Name: "Unauthorized",
						Slug: "unauthorized",
					},
				)

				if !errors.Is(err, workspaces.ErrAccessDenied) {
					t.Fatalf(
						"expected access denied, got %v",
						err,
					)
				}
			})
		}

		result, err := fixture.service.List(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(result) != 0 {
			t.Error("unauthorized project was created")
		}

		count, err := store.Client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(fixture.workspaceID),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 0 {
			t.Error("unexpected audit event for unauthorized creation")
		}
	})

	t.Run("isolates workspaces", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		_, err := fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name: "Primary Backend",
				Slug: "backend",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = fixture.service.Create(
			ctx,
			fixture.outsiderID,
			fixture.otherWorkspaceID,
			CreateInput{
				Name: "Secondary Backend",
				Slug: "backend",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		result, err := fixture.service.List(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(result) != 1 ||
			result[0].Name != "Primary Backend" {
			t.Errorf("unexpected projects: %+v", result)
		}

		result, err = fixture.service.List(
			ctx,
			fixture.outsiderID,
			fixture.otherWorkspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(result) != 1 ||
			result[0].Name != "Secondary Backend" {
			t.Errorf("unexpected projects: %+v", result)
		}

		_, err = fixture.service.List(
			ctx,
			fixture.outsiderID,
			fixture.workspaceID,
		)

		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}
	})

	t.Run("rejects duplicate slug in workspace", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		input := CreateInput{
			Name: "Backend",
			Slug: "backend",
		}

		_, err := fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			input,
		)

		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected conflict, got %v", err)
		}

		count, err := store.Client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(fixture.workspaceID),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 1 {
			t.Errorf("expected one audit event, got %d", count)
		}
	})

	t.Run("rejects invalid project input", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		_, err := fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name: "Backend",
				Slug: "invalid slug",
			},
		)

		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected invalid input, got %v", err)
		}

		result, err := fixture.service.List(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(result) != 0 {
			t.Error("invalid project was persisted")
		}
	})

	t.Run("records project creation audit event", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		result, err := fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name: "Audited Project",
				Slug: "audited-project",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		projectID, err := uuid.Parse(result.ID)
		if err != nil {
			t.Fatal(err)
		}

		event, err := store.Client.AuditEvent.Query().
			Where(auditevent.ResourceIDEQ(projectID)).
			Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if event.Action != string(audit.ActionProjectCreated) ||
			event.ResourceType != string(audit.ResourceProject) ||
			event.ActorType != auditevent.ActorTypeUser ||
			event.ActorID == nil ||
			*event.ActorID != fixture.ownerID ||
			event.WorkspaceID == nil ||
			*event.WorkspaceID != fixture.workspaceID ||
			event.ResourceID == nil ||
			*event.ResourceID != projectID ||
			event.Outcome != auditevent.OutcomeSuccess ||
			event.CreatedAt.IsZero() {
			t.Errorf("unexpected audit event: %+v", event)
		}
	})

	t.Run("rolls back project when audit fails", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		expectedErr := errors.New("audit persistence failed")

		store.Client.AuditEvent.Use(
			func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(
					func(
						ctx context.Context,
						mutation ent.Mutation,
					) (ent.Value, error) {
						event, ok := mutation.(*ent.AuditEventMutation)

						if ok && event.Op() == ent.OpCreate {
							id, exists := event.WorkspaceID()

							if exists && id == fixture.workspaceID {
								return nil, expectedErr
							}
						}

						return next.Mutate(ctx, mutation)
					},
				)
			},
		)

		_, err := fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name: "Rollback Project",
				Slug: "rollback-project",
			},
		)

		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected audit failure, got %v", err)
		}

		result, err := fixture.service.List(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(result) != 0 {
			t.Error("project persisted despite audit failure")
		}

		count, err := store.Client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(fixture.workspaceID),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 0 {
			t.Error("audit event persisted despite rollback")
		}
	})
}
