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
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectLifecycle(t *testing.T) {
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

	t.Run("authorized roles can archive and restore projects", func(t *testing.T) {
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
			{"owner", fixture.ownerID},
			{"admin", fixture.adminID},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				original := createLifecycleTestProject(
					t,
					ctx,
					fixture.service,
					fixture.ownerID,
					fixture.workspaceID,
					test.name,
				)

				projectID := lifecycleProjectID(t, original)

				if original.ArchivedAt != nil {
					t.Fatal("new project must be active")
				}

				archiveRequestID := uuid.New()

				archived, err := fixture.service.Archive(
					logging.WithRequestID(ctx, archiveRequestID),
					test.userID,
					fixture.workspaceID,
					projectID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if !archived.Changed {
					t.Fatal("archive must change project state")
				}

				if archived.Project.ArchivedAt == nil ||
					archived.Project.ArchivedAt.IsZero() {
					t.Fatal("missing archival timestamp")
				}

				requireLifecycleMetadata(
					t,
					original,
					archived.Project,
				)

				if !archived.Project.UpdatedAt.After(original.UpdatedAt) {
					t.Error("archive must update the modification timestamp")
				}

				requireLifecycleAuditEvent(
					t,
					ctx,
					store.Client,
					projectID,
					fixture.workspaceID,
					test.userID,
					archiveRequestID,
					audit.ActionProjectArchived,
				)

				repeatedArchive, err := fixture.service.Archive(
					logging.WithRequestID(ctx, uuid.New()),
					test.userID,
					fixture.workspaceID,
					projectID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if repeatedArchive.Changed {
					t.Fatal("repeated archive must be a no-op")
				}

				requireLifecycleState(
					t,
					archived.Project,
					repeatedArchive.Project,
				)

				restoreRequestID := uuid.New()

				restored, err := fixture.service.Restore(
					logging.WithRequestID(ctx, restoreRequestID),
					test.userID,
					fixture.workspaceID,
					projectID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if !restored.Changed {
					t.Fatal("restore must change project state")
				}

				if restored.Project.ArchivedAt != nil {
					t.Fatal("restored project must be active")
				}

				requireLifecycleMetadata(
					t,
					original,
					restored.Project,
				)

				if !restored.Project.UpdatedAt.After(
					archived.Project.UpdatedAt,
				) {
					t.Error("restore must update the modification timestamp")
				}

				requireLifecycleAuditEvent(
					t,
					ctx,
					store.Client,
					projectID,
					fixture.workspaceID,
					test.userID,
					restoreRequestID,
					audit.ActionProjectRestored,
				)

				repeatedRestore, err := fixture.service.Restore(
					logging.WithRequestID(ctx, uuid.New()),
					test.userID,
					fixture.workspaceID,
					projectID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if repeatedRestore.Changed {
					t.Fatal("repeated restore must be a no-op")
				}

				requireLifecycleState(
					t,
					restored.Project,
					repeatedRestore.Project,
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
	})

	t.Run("separates active and archived project lists", func(t *testing.T) {
		fixture := newProjectFixture(
			t,
			ctx,
			store.Client,
			hash,
		)

		active := createLifecycleTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"active",
		)

		archived := createLifecycleTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"archived",
		)

		archivedID := lifecycleProjectID(t, archived)

		result, err := fixture.service.Archive(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			archivedID,
		)
		if err != nil {
			t.Fatal(err)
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
			t.Run(reader.name, func(t *testing.T) {
				activeProjects, err := fixture.service.List(
					ctx,
					reader.userID,
					fixture.workspaceID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if len(activeProjects) != 1 {
					t.Fatalf(
						"expected one active project, got %+v",
						activeProjects,
					)
				}

				requireLifecycleState(
					t,
					active,
					activeProjects[0],
				)

				archivedProjects, err := fixture.service.ListArchived(
					ctx,
					reader.userID,
					fixture.workspaceID,
				)
				if err != nil {
					t.Fatal(err)
				}

				if len(archivedProjects) != 1 {
					t.Fatalf(
						"expected one archived project, got %+v",
						archivedProjects,
					)
				}

				requireLifecycleState(
					t,
					result.Project,
					archivedProjects[0],
				)

				details, err := fixture.service.Get(
					ctx,
					reader.userID,
					fixture.workspaceID,
					archivedID,
				)
				if err != nil {
					t.Fatal(err)
				}

				requireLifecycleState(
					t,
					result.Project,
					details,
				)
			})
		}

		_, err = fixture.service.ListArchived(
			ctx,
			fixture.outsiderID,
			fixture.workspaceID,
		)
		if !errors.Is(err, workspaces.ErrAccessDenied) {
			t.Fatalf("expected access denied, got %v", err)
		}

		restored, err := fixture.service.Restore(
			ctx,
			fixture.adminID,
			fixture.workspaceID,
			archivedID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !restored.Changed ||
			restored.Project.ArchivedAt != nil {
			t.Fatal("expected restored project")
		}

		activeProjects, err := fixture.service.List(
			ctx,
			fixture.viewerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(activeProjects) != 2 {
			t.Fatalf(
				"expected two active projects, got %+v",
				activeProjects,
			)
		}

		archivedProjects, err := fixture.service.ListArchived(
			ctx,
			fixture.viewerID,
			fixture.workspaceID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if archivedProjects == nil || len(archivedProjects) != 0 {
			t.Fatalf(
				"expected empty archived list, got %+v",
				archivedProjects,
			)
		}
	})

	t.Run("enforces roles and workspace boundaries", func(t *testing.T) {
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

		localProject := createLifecycleTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"local",
		)

		foreignProject := createLifecycleTestProject(
			t,
			ctx,
			foreign.service,
			foreign.ownerID,
			foreign.workspaceID,
			"foreign",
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
				name:        "missing project",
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
				_, err := fixture.service.Archive(
					ctx,
					test.userID,
					test.workspaceID,
					test.projectID,
				)
				if !errors.Is(err, test.expectedErr) {
					t.Fatalf(
						"archive: expected %v, got %v",
						test.expectedErr,
						err,
					)
				}

				_, err = fixture.service.Restore(
					ctx,
					test.userID,
					test.workspaceID,
					test.projectID,
				)
				if !errors.Is(err, test.expectedErr) {
					t.Fatalf(
						"restore: expected %v, got %v",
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

		requireLifecycleState(
			t,
			localProject,
			localRecord,
		)

		foreignRecord, err := foreign.service.Get(
			ctx,
			foreign.ownerID,
			foreign.workspaceID,
			foreignID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(
			t,
			foreignProject,
			foreignRecord,
		)

		requireLifecycleAuditCount(
			t,
			ctx,
			store.Client,
			localID,
			0,
		)

		requireLifecycleAuditCount(
			t,
			ctx,
			store.Client,
			foreignID,
			0,
		)

		// Restore authorization must also be enforced when
		// the project is actually archived.
		archived, err := fixture.service.Archive(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			localID,
		)
		if err != nil {
			t.Fatal(err)
		}

		for _, userID := range []uuid.UUID{
			fixture.memberID,
			fixture.viewerID,
			fixture.outsiderID,
		} {
			_, err := fixture.service.Restore(
				ctx,
				userID,
				fixture.workspaceID,
				localID,
			)
			if !errors.Is(err, workspaces.ErrAccessDenied) {
				t.Fatalf("expected access denied, got %v", err)
			}
		}

		record, err := fixture.service.Get(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			localID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(
			t,
			archived.Project,
			record,
		)

		requireLifecycleAuditCount(
			t,
			ctx,
			store.Client,
			localID,
			1,
		)
	})

	t.Run("archived projects are read-only and retain their slug", func(t *testing.T) {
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
			"reserved-slug",
		)

		projectID := lifecycleProjectID(t, original)

		archived, err := fixture.service.Archive(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		for _, userID := range []uuid.UUID{
			fixture.ownerID,
			fixture.adminID,
			fixture.memberID,
		} {
			_, err := fixture.service.Update(
				ctx,
				userID,
				fixture.workspaceID,
				projectID,
				UpdateInput{
					Name:        "Modified",
					Slug:        "modified",
					Description: "Modified description",
				},
			)

			if !errors.Is(err, ErrConflict) {
				t.Fatalf("expected archived project conflict, got %v", err)
			}
		}

		_, err = fixture.service.Update(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			projectID,
			UpdateInput{
				Name:        original.Name,
				Slug:        original.Slug,
				Description: original.Description,
			},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected archived no-op update to be rejected, got %v", err)
		}

		_, err = fixture.service.Create(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			CreateInput{
				Name: "Duplicate",
				Slug: original.Slug,
			},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected reserved slug conflict, got %v", err)
		}

		other := createLifecycleTestProject(
			t,
			ctx,
			fixture.service,
			fixture.ownerID,
			fixture.workspaceID,
			"other",
		)

		_, err = fixture.service.Update(
			ctx,
			fixture.ownerID,
			fixture.workspaceID,
			lifecycleProjectID(t, other),
			UpdateInput{
				Name:        other.Name,
				Slug:        original.Slug,
				Description: other.Description,
			},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected reserved slug conflict, got %v", err)
		}

		current, err := fixture.service.Get(
			ctx,
			fixture.viewerID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireLifecycleState(
			t,
			archived.Project,
			current,
		)

		count, err := store.Client.AuditEvent.
			Query().
			Where(
				auditevent.ResourceIDEQ(projectID),
				auditevent.ActionEQ(string(audit.ActionProjectUpdated)),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 0 {
			t.Fatal("archived project update created an audit event")
		}

		_, err = fixture.service.Restore(
			ctx,
			fixture.adminID,
			fixture.workspaceID,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		updated, err := fixture.service.Update(
			ctx,
			fixture.memberID,
			fixture.workspaceID,
			projectID,
			UpdateInput{
				Name:        "Restored project",
				Slug:        original.Slug,
				Description: original.Description,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if !updated.Changed ||
			updated.Project.ArchivedAt != nil ||
			updated.Project.Name != "Restored project" ||
			updated.Project.ID != original.ID {
			t.Fatalf("unexpected restored project update: %+v", updated)
		}
	})

	t.Run("rolls back lifecycle changes when audit persistence fails", func(t *testing.T) {
		tests := []struct {
			name   string
			action audit.Action
		}{
			{"archive", audit.ActionProjectArchived},
			{"restore", audit.ActionProjectRestored},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				fixture := newProjectFixture(
					t,
					ctx,
					store.Client,
					hash,
				)

				before := createLifecycleTestProject(
					t,
					ctx,
					fixture.service,
					fixture.ownerID,
					fixture.workspaceID,
					test.name,
				)

				projectID := lifecycleProjectID(t, before)

				expectedCount := 0

				if test.action == audit.ActionProjectRestored {
					result, err := fixture.service.Archive(
						ctx,
						fixture.ownerID,
						fixture.workspaceID,
						projectID,
					)
					if err != nil {
						t.Fatal(err)
					}

					before = result.Project
					expectedCount = 1
				}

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
										action == string(test.action) {
										return nil, expectedErr
									}
								}

								return next.Mutate(ctx, mutation)
							},
						)
					},
				)

				var err error

				if test.action == audit.ActionProjectArchived {
					_, err = fixture.service.Archive(
						ctx,
						fixture.ownerID,
						fixture.workspaceID,
						projectID,
					)
				} else {
					_, err = fixture.service.Restore(
						ctx,
						fixture.ownerID,
						fixture.workspaceID,
						projectID,
					)
				}

				if !errors.Is(err, expectedErr) {
					t.Fatalf("expected audit failure, got %v", err)
				}

				after, err := fixture.service.Get(
					ctx,
					fixture.ownerID,
					fixture.workspaceID,
					projectID,
				)
				if err != nil {
					t.Fatal(err)
				}

				requireLifecycleState(
					t,
					before,
					after,
				)

				requireLifecycleAuditCount(
					t,
					ctx,
					store.Client,
					projectID,
					expectedCount,
				)
			})
		}
	})

	t.Run("concurrent archive requests create only one audit event", func(t *testing.T) {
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
			"concurrent",
		)

		projectID := lifecycleProjectID(t, original)

		type outcome struct {
			result LifecycleResult
			err    error
		}

		start := make(chan struct{})
		outcomes := make(chan outcome, 2)

		for _, userID := range []uuid.UUID{
			fixture.ownerID,
			fixture.adminID,
		} {
			go func(userID uuid.UUID) {
				<-start

				result, err := fixture.service.Archive(
					logging.WithRequestID(ctx, uuid.New()),
					userID,
					fixture.workspaceID,
					projectID,
				)

				outcomes <- outcome{
					result: result,
					err:    err,
				}
			}(userID)
		}

		close(start)

		changed := 0

		for range 2 {
			result := <-outcomes

			if result.err != nil {
				if !errors.Is(result.err, ErrConflict) {
					t.Errorf("unexpected archive error: %v", result.err)
				}

				continue
			}

			if result.result.Changed {
				changed++
			}
		}

		if changed != 1 {
			t.Fatalf(
				"expected exactly one state change, got %d",
				changed,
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

		if current.ArchivedAt == nil {
			t.Fatal("project must be archived")
		}

		requireLifecycleAuditCount(
			t,
			ctx,
			store.Client,
			projectID,
			1,
		)
	})
}

func createLifecycleTestProject(
	t *testing.T,
	ctx context.Context,
	service *Service,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	slug string,
) Summary {
	t.Helper()

	created, err := service.Create(
		ctx,
		userID,
		workspaceID,
		CreateInput{
			Name:        "Lifecycle test project",
			Slug:        slug,
			Description: "Project archival integration test",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Reload persisted timestamps to account for PostgreSQL
	// timestamp precision.
	result, err := service.Get(
		ctx,
		userID,
		workspaceID,
		lifecycleProjectID(t, created),
	)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func lifecycleProjectID(
	t *testing.T,
	item Summary,
) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(item.ID)
	if err != nil || id == uuid.Nil {
		t.Fatalf("invalid project ID: %q", item.ID)
	}

	return id
}

func requireLifecycleMetadata(
	t *testing.T,
	expected Summary,
	actual Summary,
) {
	t.Helper()

	if actual.ID != expected.ID ||
		actual.WorkspaceID != expected.WorkspaceID ||
		actual.Name != expected.Name ||
		actual.Slug != expected.Slug ||
		actual.Description != expected.Description ||
		!actual.CreatedAt.Equal(expected.CreatedAt) {
		t.Fatalf(
			"project metadata changed unexpectedly:\nexpected: %+v\nactual: %+v",
			expected,
			actual,
		)
	}
}

func requireLifecycleState(
	t *testing.T,
	expected Summary,
	actual Summary,
) {
	t.Helper()

	requireLifecycleMetadata(
		t,
		expected,
		actual,
	)

	if !actual.UpdatedAt.Equal(expected.UpdatedAt) {
		t.Fatalf(
			"unexpected modification timestamp: expected %v, got %v",
			expected.UpdatedAt,
			actual.UpdatedAt,
		)
	}

	if (expected.ArchivedAt == nil) != (actual.ArchivedAt == nil) {
		t.Fatal("unexpected archival state")
	}

	if expected.ArchivedAt != nil &&
		!actual.ArchivedAt.Equal(*expected.ArchivedAt) {
		t.Fatalf(
			"unexpected archive timestamp: expected %v, got %v",
			expected.ArchivedAt,
			actual.ArchivedAt,
		)
	}
}

func requireLifecycleAuditEvent(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	projectID uuid.UUID,
	workspaceID uuid.UUID,
	actorID uuid.UUID,
	requestID uuid.UUID,
	action audit.Action,
) {
	t.Helper()

	event, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(projectID),
			auditevent.ActionEQ(string(action)),
		).
		Only(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if event.ActorType != auditevent.ActorTypeUser ||
		event.ActorID == nil ||
		*event.ActorID != actorID ||
		event.WorkspaceID == nil ||
		*event.WorkspaceID != workspaceID ||
		event.ResourceID == nil ||
		*event.ResourceID != projectID ||
		event.ResourceType != string(audit.ResourceProject) ||
		event.Action != string(action) ||
		event.Outcome != auditevent.OutcomeSuccess ||
		event.RequestID == nil ||
		*event.RequestID != requestID ||
		event.CreatedAt.IsZero() {
		t.Fatalf("unexpected lifecycle audit event: %+v", event)
	}
}

func requireLifecycleAuditCount(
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
			auditevent.ActionIn(
				string(audit.ActionProjectArchived),
				string(audit.ActionProjectRestored),
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d lifecycle audit events, got %d",
			expected,
			count,
		)
	}
}
