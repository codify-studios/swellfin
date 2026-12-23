package projects

import (
	"context"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectDelete(t *testing.T) {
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

	t.Run("owner deletes archived project and preserves audit history", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		archived := createArchivedDeletionTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"delete-project",
		)

		projectID := lifecycleProjectID(t, archived)

		previousEvents, err := store.Client.AuditEvent.
			Query().
			Where(
				auditevent.ResourceIDEQ(projectID),
				auditevent.ResourceTypeEQ(string(audit.ResourceProject)),
			).
			All(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if len(previousEvents) != 2 {
			t.Fatalf(
				"expected creation and archival audit events, got %d",
				len(previousEvents),
			)
		}

		requestID := uuid.New()

		result, err := fixture.service.Delete(
			logging.WithRequestID(ctx, requestID),
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			DeleteInput{
				ConfirmationSlug: archived.Slug,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if result.ProjectID != projectID.String() ||
			result.WorkspaceID != fixture.workspaceID.String() {
			t.Fatalf("unexpected deletion result: %+v", result)
		}

		exists, err := store.Client.Project.
			Query().
			Where(project.IDEQ(projectID)).
			Exist(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if exists {
			t.Fatal("deleted project still exists in the database")
		}

		for _, userID := range []uuid.UUID{
			fixture.ownerID,
			fixture.adminID,
			fixture.memberID,
			fixture.viewerID,
		} {
			_, err := fixture.service.Get(
				ctx,
				userID,
				fixture.workspaceID,
				projectID,
			)
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf(
					"expected deleted project to be inaccessible, got %v",
					err,
				)
			}
		}

		activeProjects, err := fixture.service.List(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if activeProjects == nil || len(activeProjects) != 0 {
			t.Fatalf(
				"expected empty active project list, got %+v",
				activeProjects,
			)
		}

		archivedProjects, err := fixture.service.ListArchived(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if archivedProjects == nil || len(archivedProjects) != 0 {
			t.Fatalf(
				"expected empty archived project list, got %+v",
				archivedProjects,
			)
		}

		requireLifecycleAuditEvent(
			t,
			ctx,
			store.Client,
			projectID,
			fixture.workspaceID,
			fixture.ownerID,
			requestID,
			audit.ActionProjectDeleted,
		)

		for _, previous := range previousEvents {
			current, err := store.Client.AuditEvent.Get(
				ctx,
				previous.ID,
			)
			if err != nil {
				t.Fatalf(
					"existing audit event was not preserved: %v",
					err,
				)
			}

			if current.Action != previous.Action ||
				current.ResourceID == nil ||
				*current.ResourceID != projectID ||
				!current.CreatedAt.Equal(previous.CreatedAt) {
				t.Fatalf(
					"previous audit event changed unexpectedly: %+v",
					current,
				)
			}
		}

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)

		_, err = fixture.service.Delete(
			logging.WithRequestID(ctx, uuid.New()),
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			DeleteInput{
				ConfirmationSlug: archived.Slug,
			},
		)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf(
				"expected repeated deletion to return not found, got %v",
				err,
			)
		}

		_, err = fixture.service.Restore(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf(
				"expected deleted project restoration to fail, got %v",
				err,
			)
		}

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)

		recreated, err := fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name:        "Recreated project",
				Slug:        archived.Slug,
				Description: "Reuses a released project slug",
			},
		)
		if err != nil {
			t.Fatalf(
				"expected deleted project slug to be released, got %v",
				err,
			)
		}

		if recreated.ID == archived.ID ||
			recreated.Slug != archived.Slug ||
			recreated.ArchivedAt != nil {
			t.Fatalf(
				"unexpected recreated project: %+v",
				recreated,
			)
		}

		_, err = fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf(
				"reusing the slug must not restore the old project, got %v",
				err,
			)
		}

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)
	})

	t.Run("rejects deletion of active projects", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		original := createLifecycleTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"active-project",
		)

		projectID := lifecycleProjectID(t, original)

		_, err := fixture.service.Delete(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			DeleteInput{
				ConfirmationSlug: original.Slug,
			},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf(
				"expected active project deletion conflict, got %v",
				err,
			)
		}

		current, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(t, original, current)

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)
	})

	t.Run("requires exact slug confirmation", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		archived := createArchivedDeletionTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"confirmation-test",
		)

		projectID := lifecycleProjectID(t, archived)

		tests := []struct {
			name         string
			confirmation string
		}{
			{"empty confirmation", ""},
			{"wrong slug", "another-project"},
			{"project name instead of slug", archived.Name},
			{"uppercase slug", "CONFIRMATION-TEST"},
			{"leading whitespace", " " + archived.Slug},
			{"trailing whitespace", archived.Slug + " "},
			{"partial slug", "confirmation"},
			{"null byte", archived.Slug + "\x00"},
			{"invalid UTF-8", string([]byte{0xff})},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				_, err := fixture.service.Delete(
					ctx,
					fixture.ownerID,
					fixture.workspaceID,
					projectID,
					DeleteInput{
						ConfirmationSlug: test.confirmation,
					},
				)
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf(
						"expected invalid confirmation, got %v",
						err,
					)
				}
			})
		}

		current, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(t, archived, current)

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)
	})

	t.Run("enforces owner permission and workspace boundaries", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		foreign := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		localProject := createArchivedDeletionTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"isolated-project",
		)

		foreignProject := createArchivedDeletionTestProject(
			t,
			ctx,
			foreign.service,
			foreign.ownerID,
			foreign.workspaceID,
			"isolated-project",
		)

		localID := lifecycleProjectID(t, localProject)
		foreignID := lifecycleProjectID(t, foreignProject)

		tests := []struct {
			name        string
			userID      uuid.UUID
			workspaceID uuid.UUID
			projectID   uuid.UUID
			expectedErr error
		}{
			{
				name:        "admin",
				userID:      fixture.adminID,
				workspaceID: fixture.workspaceID,
				projectID:   localID,
				expectedErr: workspaces.ErrAccessDenied,
			},
			{
				name:        "member",
				userID:      fixture.memberID,
				workspaceID: fixture.workspaceID,
				projectID:   localID,
				expectedErr: workspaces.ErrAccessDenied,
			},
			{
				name:        "viewer",
				userID:      fixture.viewerID,
				workspaceID: fixture.workspaceID,
				projectID:   localID,
				expectedErr: workspaces.ErrAccessDenied,
			},
			{
				name:        "outsider",
				userID:      fixture.outsiderID,
				workspaceID: fixture.workspaceID,
				projectID:   localID,
				expectedErr: workspaces.ErrAccessDenied,
			},
			{
				name:        "foreign workspace",
				userID:      fixture.ownerID,
				workspaceID: foreign.workspaceID,
				projectID:   foreignID,
				expectedErr: workspaces.ErrAccessDenied,
			},
			{
				name:        "foreign project ID",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   foreignID,
				expectedErr: ErrNotFound,
			},
			{
				name:        "foreign project in another authorized workspace",
				userID:      fixture.outsiderID,
				workspaceID: fixture.otherWorkspaceID,
				projectID:   localID,
				expectedErr: ErrNotFound,
			},
			{
				name:        "unknown project",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   uuid.New(),
				expectedErr: ErrNotFound,
			},
			{
				name:        "missing user ID",
				userID:      uuid.Nil,
				workspaceID: fixture.workspaceID,
				projectID:   localID,
				expectedErr: workspaces.ErrAccessDenied,
			},
			{
				name:        "missing workspace ID",
				userID:      fixture.ownerID,
				workspaceID: uuid.Nil,
				projectID:   localID,
				expectedErr: ErrInvalidInput,
			},
			{
				name:        "missing project ID",
				userID:      fixture.ownerID,
				workspaceID: fixture.workspaceID,
				projectID:   uuid.Nil,
				expectedErr: ErrInvalidInput,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				_, err := fixture.service.Delete(
					ctx,
					test.userID,
					test.workspaceID,
					test.projectID,
					DeleteInput{
						ConfirmationSlug: localProject.Slug,
					},
				)
				if !errors.Is(err, test.expectedErr) {
					t.Fatalf(
						"expected %v, got %v",
						test.expectedErr,
						err,
					)
				}
			})
		}

		localRecord, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			localID,
		)
		if err != nil {
			t.Fatal(err)
		}

		foreignRecord, err := foreign.service.Get(
			ctx,
			foreign.ownerID,
			foreign.workspaceID,
			foreignID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(t, localProject, localRecord)
		requireLifecycleState(t, foreignProject, foreignRecord)

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			localID,
			0,
		)

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			foreignID,
			0,
		)
	})

	t.Run("rolls back project deletion when audit persistence fails", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		archived := createArchivedDeletionTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"rollback-delete",
		)

		projectID := lifecycleProjectID(t, archived)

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
							resourceID, hasResource := event.ResourceID()
							action, hasAction := event.Action()

							if hasResource &&
								resourceID == projectID &&
								hasAction &&
								action == string(audit.ActionProjectDeleted) {
								return nil, expectedErr
							}
						}

						return next.Mutate(ctx, mutation)
					},
				)
			},
		)

		_, err := fixture.service.Delete(
			logging.WithRequestID(ctx, uuid.New()),
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			DeleteInput{
				ConfirmationSlug: archived.Slug,
			},
		)
		if !errors.Is(err, expectedErr) {
			t.Fatalf(
				"expected audit persistence failure, got %v",
				err,
			)
		}

		current, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(t, archived, current)

		_, err = fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name: "Duplicate project",
				Slug: archived.Slug,
			},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf(
				"expected rollback to preserve slug reservation, got %v",
				err,
			)
		}

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)

		requireLifecycleAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)
	})

	t.Run("concurrent deletions produce exactly one successful audit event", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		archived := createArchivedDeletionTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"concurrent-delete",
		)

		projectID := lifecycleProjectID(t, archived)

		type outcome struct {
			result DeleteResult
			err    error
		}

		start := make(chan struct{})
		outcomes := make(chan outcome, 2)

		for range 2 {
			go func() {
				<-start

				result, err := fixture.service.Delete(
					logging.WithRequestID(ctx, uuid.New()),
					fixture.ownerID,
					fixture.workspaceID,
					projectID,
					DeleteInput{
						ConfirmationSlug: archived.Slug,
					},
				)

				outcomes <- outcome{
					result: result,
					err:    err,
				}
			}()
		}

		close(start)

		successful := 0

		for range 2 {
			result := <-outcomes

			if result.err != nil {
				if !errors.Is(result.err, ErrConflict) &&
					!errors.Is(result.err, ErrNotFound) {
					t.Errorf(
						"unexpected concurrent deletion error: %v",
						result.err,
					)
				}

				continue
			}

			successful++

			if result.result.ProjectID != projectID.String() ||
				result.result.WorkspaceID != fixture.workspaceID.String() {
				t.Errorf(
					"unexpected deletion response: %+v",
					result.result,
				)
			}
		}

		if successful != 1 {
			t.Fatalf(
				"expected exactly one successful deletion, got %d",
				successful,
			)
		}

		_, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected deleted project, got %v", err)
		}

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)
	})

	t.Run("concurrent deletion and restoration cannot both succeed", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		archived := createArchivedDeletionTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"concurrent-restore",
		)

		projectID := lifecycleProjectID(t, archived)

		type outcome struct {
			operation string
			changed   bool
			err       error
		}

		start := make(chan struct{})
		outcomes := make(chan outcome, 2)

		go func() {
			<-start

			_, err := fixture.service.Delete(
				logging.WithRequestID(ctx, uuid.New()),
				fixture.ownerID,
				fixture.workspaceID,
				projectID,
				DeleteInput{
					ConfirmationSlug: archived.Slug,
				},
			)

			outcomes <- outcome{
				operation: "delete",
				changed:   err == nil,
				err:       err,
			}
		}()

		go func() {
			<-start

			result, err := fixture.service.Restore(
				logging.WithRequestID(ctx, uuid.New()),
				fixture.adminID,
				fixture.workspaceID,
				projectID,
			)

			outcomes <- outcome{
				operation: "restore",
				changed:   result.Changed,
				err:       err,
			}
		}()

		close(start)

		successful := 0
		deleted := false

		for range 2 {
			result := <-outcomes

			if result.err != nil {
				if !errors.Is(result.err, ErrConflict) &&
					!errors.Is(result.err, ErrNotFound) {
					t.Errorf(
						"unexpected concurrent %s error: %v",
						result.operation,
						result.err,
					)
				}

				continue
			}

			if !result.changed {
				t.Errorf(
					"unexpected no-op for %s",
					result.operation,
				)

				continue
			}

			successful++

			if result.operation == "delete" {
				deleted = true
			}
		}

		if successful != 1 {
			t.Fatalf(
				"expected exactly one successful state change, got %d",
				successful,
			)
		}

		current, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)

		if deleted {
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf(
					"expected project deletion, got %v",
					err,
				)
			}

			requireProjectDeletionAuditCount(
				t,
				ctx,
				store.Client,
				projectID,
				1,
			)

			requireLifecycleAuditCount(
				t,
				ctx,
				store.Client,
				projectID,
				1,
			)

			return
		}

		if err != nil {
			t.Fatal(err)
		}

		if current.ArchivedAt != nil {
			t.Fatal("restored project must be active")
		}

		requireLifecycleMetadata(t, archived, current)

		requireProjectDeletionAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			0,
		)

		requireLifecycleAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			2,
		)
	})
}

func createArchivedDeletionTestProject(
	t *testing.T,
	ctx context.Context,
	service *Service,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	slug string,
) Summary {
	t.Helper()

	created := createLifecycleTestProject(
		t,
		ctx,
		service,
		userID,
		workspaceID,
		slug,
	)

	projectID := lifecycleProjectID(t, created)

	result, err := service.Archive(
		logging.WithRequestID(ctx, uuid.New()),
		userID,
		workspaceID,
		projectID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Changed ||
		result.Project.ArchivedAt == nil {
		t.Fatal("expected project to be archived")
	}

	return result.Project
}

func requireProjectDeletionAuditCount(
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
			auditevent.ResourceTypeEQ(string(audit.ResourceProject)),
			auditevent.ActionEQ(string(audit.ActionProjectDeleted)),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d deletion audit events, got %d",
			expected,
			count,
		)
	}
}
