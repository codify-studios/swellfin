package projects

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectUpdate(t *testing.T) {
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

	t.Run("updates projects for authorized roles", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original, projectID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"original-project",
		)

		editors := []struct {
			name   string
			userID uuid.UUID
		}{
			{"owner", fixture.ownerID},
			{"admin", fixture.adminID},
			{"member", fixture.memberID},
		}

		previous := original

		for _, editor := range editors {
			t.Run(editor.name, func(t *testing.T) {
				requestID := uuid.New()

				requestCtx := logging.WithRequestID(
					ctx,
					requestID,
				)

				input := UpdateInput{
					Name:        "  Updated by " + editor.name + "  ",
					Slug:        "UPDATED-" + editor.name,
					Description: "  Updated description  ",
				}

				result, err := fixture.service.Update(
					requestCtx,
					editor.userID,
					fixture.workspaceID,
					projectID,
					input,
				)
				if err != nil {
					t.Fatal(err)
				}

				if !result.Changed {
					t.Fatal("expected project to change")
				}

				updated := result.Project

				if updated.ID != original.ID ||
					updated.WorkspaceID != original.WorkspaceID ||
					updated.Name != strings.TrimSpace(input.Name) ||
					updated.Slug != strings.ToLower(input.Slug) ||
					updated.Description != strings.TrimSpace(input.Description) {

					t.Errorf("unexpected project: %+v", updated)
				}

				if !updated.CreatedAt.Equal(original.CreatedAt) {
					t.Error("creation timestamp changed")
				}

				if !updated.UpdatedAt.After(previous.UpdatedAt) {
					t.Error("update timestamp did not advance")
				}

				persisted, err := fixture.service.Get(
					ctx,
					fixture.viewerID,
					fixture.workspaceID,
					projectID,
				)
				if err != nil {
					t.Fatal(err)
				}

				requireUnchangedProject(
					t,
					persisted,
					updated,
				)

				event, err := store.Client.AuditEvent.
					Query().
					Where(
						auditevent.ResourceIDEQ(projectID),
						auditevent.ActionEQ(
							string(audit.ActionProjectUpdated),
						),
						auditevent.RequestIDEQ(requestID),
					).
					Only(ctx)
				if err != nil {
					t.Fatal(err)
				}

				if event.WorkspaceID == nil ||
					*event.WorkspaceID != fixture.workspaceID ||
					event.ActorID == nil ||
					*event.ActorID != editor.userID ||
					event.ActorType != auditevent.ActorTypeUser ||
					event.ResourceType != string(audit.ResourceProject) ||
					event.ResourceID == nil ||
					*event.ResourceID != projectID ||
					event.Outcome != auditevent.OutcomeSuccess ||
					event.RequestID == nil ||
					*event.RequestID != requestID {

					t.Errorf("unexpected audit event: %+v", event)
				}

				previous = updated
			})
		}

		requireProjectUpdateAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			3,
		)
	})

	t.Run("does not mutate unchanged project metadata", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original, projectID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"unchanged-project",
		)

		result, err := fixture.service.Update(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			UpdateInput{
				Name:        "  " + original.Name + "  ",
				Slug:        strings.ToUpper(original.Slug),
				Description: "  " + original.Description + "  ",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if result.Changed {
			t.Error("unchanged metadata triggered an update")
		}

		requireUnchangedProject(
			t,
			result.Project,
			original,
		)

		requireProjectUpdateAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)
	})

	t.Run("enforces workspace boundaries and roles", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original, projectID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"protected-project",
		)

		foreign, foreignID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.outsiderID,
			fixture.otherWorkspaceID,
			"foreign-project",
		)

		tests := []struct {
			name        string
			userID      uuid.UUID
			workspaceID uuid.UUID
			projectID   uuid.UUID
			want        error
		}{
			{
				name:        "viewer",
				userID:      fixture.viewerID,
				workspaceID: fixture.workspaceID,
				projectID:   projectID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "outsider",
				userID:      fixture.outsiderID,
				workspaceID: fixture.workspaceID,
				projectID:   projectID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "foreign workspace",
				userID:      fixture.ownerID,
				workspaceID: fixture.otherWorkspaceID,
				projectID:   foreignID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "foreign project ID",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   foreignID,
				want:        ErrNotFound,
			},
			{
				name:        "missing project",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   uuid.New(),
				want:        ErrNotFound,
			},
			{
				name:        "missing user ID",
				userID:      uuid.Nil,
				workspaceID: fixture.workspaceID,
				projectID:   projectID,
				want:        workspaces.ErrAccessDenied,
			},
			{
				name:        "missing workspace ID",
				userID:      fixture.ownerID,
				workspaceID: uuid.Nil,
				projectID:   projectID,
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
				result, err := fixture.service.Update(
					ctx,
					test.userID,
					test.workspaceID,
					test.projectID,
					UpdateInput{
						Name:        "Unauthorized change",
						Slug:        "unauthorized-change",
						Description: "Must not be persisted",
					},
				)

				if !errors.Is(err, test.want) {
					t.Fatalf(
						"expected %v, got %v",
						test.want,
						err,
					)
				}

				if result != (UpdateResult{}) {
					t.Errorf(
						"failed update returned data: %+v",
						result,
					)
				}
			})
		}

		persisted, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireUnchangedProject(
			t,
			persisted,
			original,
		)

		persistedForeign, err := fixture.service.Get(
			ctx,
			fixture.outsiderID,
			fixture.otherWorkspaceID,
			foreignID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireUnchangedProject(
			t,
			persistedForeign,
			foreign,
		)

		for _, id := range []uuid.UUID{
			projectID,
			foreignID,
		} {
			requireProjectUpdateAuditCount(
				t,
				ctx,
				store.Client,
				id,
				0,
			)
		}
	})

	t.Run("rejects invalid metadata", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original, projectID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"validation-project",
		)

		tests := []struct {
			name  string
			input UpdateInput
		}{
			{
				name: "empty name",
				input: UpdateInput{
					Name: "",
					Slug: "valid-slug",
				},
			},
			{
				name: "name too long",
				input: UpdateInput{
					Name: strings.Repeat("a", 121),
					Slug: "valid-slug",
				},
			},
			{
				name: "invalid slug",
				input: UpdateInput{
					Name: "Valid Name",
					Slug: "invalid slug",
				},
			},
			{
				name: "slug too long",
				input: UpdateInput{
					Name: "Valid Name",
					Slug: strings.Repeat("a", 64),
				},
			},
			{
				name: "description too long",
				input: UpdateInput{
					Name:        "Valid Name",
					Slug:        "valid-slug",
					Description: strings.Repeat("a", 1001),
				},
			},
			{
				name: "null byte in description",
				input: UpdateInput{
					Name:        "Valid Name",
					Slug:        "valid-slug",
					Description: "invalid\x00description",
				},
			},
			{
				name: "invalid UTF-8",
				input: UpdateInput{
					Name: string([]byte{0xff}),
					Slug: "valid-slug",
				},
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				result, err := fixture.service.Update(
					ctx,
					fixture.ownerID,
					fixture.workspaceID,
					projectID,
					test.input,
				)

				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf(
						"expected invalid input, got %v",
						err,
					)
				}

				if result != (UpdateResult{}) {
					t.Error("invalid update returned project data")
				}
			})
		}

		persisted, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireUnchangedProject(
			t,
			persisted,
			original,
		)

		requireProjectUpdateAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)
	})

	t.Run("enforces workspace scoped slug uniqueness", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original, projectID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"original-slug",
		)

		createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"existing-slug",
		)

		createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.outsiderID,
			fixture.otherWorkspaceID,
			"foreign-slug",
		)

		_, err := fixture.service.Update(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			UpdateInput{
				Name: "Duplicate slug",
				Slug: "existing-slug",
			},
		)

		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected slug conflict, got %v", err)
		}

		persisted, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireUnchangedProject(
			t,
			persisted,
			original,
		)

		requireProjectUpdateAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)

		result, err := fixture.service.Update(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			UpdateInput{
				Name:        "Updated Project",
				Slug:        "foreign-slug",
				Description: "",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if !result.Changed ||
			result.Project.Slug != "foreign-slug" ||
			result.Project.Description != "" {

			t.Errorf("unexpected update result: %+v", result)
		}

		requireProjectUpdateAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)
	})

	t.Run("rolls back project update when audit fails", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original, projectID := createUpdateTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"audit-rollback-project",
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

		result, err := fixture.service.Update(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			UpdateInput{
				Name:        "Must not be persisted",
				Slug:        "must-not-be-persisted",
				Description: "Transaction rollback",
			},
		)

		if !errors.Is(err, expectedErr) {
			t.Fatalf(
				"expected audit failure, got %v",
				err,
			)
		}

		if result != (UpdateResult{}) {
			t.Error("failed update returned project data")
		}

		persisted, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireUnchangedProject(
			t,
			persisted,
			original,
		)

		requireProjectUpdateAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)

		count, err := store.Client.AuditEvent.
			Query().
			Where(
				auditevent.ResourceIDEQ(projectID),
				auditevent.ActionEQ(
					string(audit.ActionProjectCreated),
				),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 1 {
			t.Errorf(
				"expected original creation event, got %d",
				count,
			)
		}
	})
}

func createUpdateTestProject(
	t *testing.T,
	ctx context.Context,
	service *Service,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	slug string,
) (Summary, uuid.UUID) {
	t.Helper()

	created, err := service.Create(
		ctx,
		userID,
		workspaceID,
		CreateInput{
			Name:        "Original Project",
			Slug:        slug,
			Description: "Original description",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	projectID, err := uuid.Parse(created.ID)
	if err != nil {
		t.Fatal(err)
	}

	persisted, err := service.Get(
		ctx,
		userID,
		workspaceID,
		projectID,
	)
	if err != nil {
		t.Fatal(err)
	}

	return persisted, projectID
}

func requireUnchangedProject(
	t *testing.T,
	actual Summary,
	expected Summary,
) {
	t.Helper()

	if actual.ID != expected.ID ||
		actual.WorkspaceID != expected.WorkspaceID ||
		actual.Name != expected.Name ||
		actual.Slug != expected.Slug ||
		actual.Description != expected.Description ||
		!actual.CreatedAt.Equal(expected.CreatedAt) ||
		!actual.UpdatedAt.Equal(expected.UpdatedAt) {

		t.Errorf(
			"expected project %+v, got %+v",
			expected,
			actual,
		)
	}
}

func requireProjectUpdateAuditCount(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	projectID uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(projectID),
			auditevent.ActionEQ(
				string(audit.ActionProjectUpdated),
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Errorf(
			"expected %d update audit events, got %d",
			expected,
			count,
		)
	}
}
