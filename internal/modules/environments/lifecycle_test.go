package environments

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func TestEnvironmentLifecycle(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)

	t.Run("archives_restores_and_deletes_environment", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		id := environmentTestID(t, item)

		archiveRequestID := uuid.New()

		archived, err := f.service.Archive(
			logging.WithRequestID(ctx, archiveRequestID),
			f.adminID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !archived.Changed ||
			archived.Environment.ArchivedAt == nil {
			t.Fatal("expected archived environment")
		}

		requireEnvironmentAuditEvent(
			t,
			ctx,
			client,
			id,
			f.workspaceID,
			f.adminID,
			archiveRequestID,
			audit.ActionEnvironmentArchived,
		)

		active, err := f.service.List(
			ctx,
			f.viewerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil || len(active) != 0 {
			t.Fatalf(
				"unexpected active environments: %+v, %v",
				active,
				err,
			)
		}

		archivedItems, err := f.service.ListArchived(
			ctx,
			f.viewerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(archivedItems) != 1 ||
			archivedItems[0].ID != item.ID {
			t.Fatal("archived environment missing")
		}

		repeated, err := f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil || repeated.Changed {
			t.Fatalf(
				"expected idempotent archive, got %+v, %v",
				repeated,
				err,
			)
		}

		requireEnvironmentState(
			t,
			archivedItems[0],
			repeated.Environment,
		)

		_, err = f.service.Update(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
			UpdateInput{Name: "Updated", Slug: "updated"},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatal("archived environment was editable")
		}

		restoreRequestID := uuid.New()

		restored, err := f.service.Restore(
			logging.WithRequestID(ctx, restoreRequestID),
			f.adminID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !restored.Changed ||
			restored.Environment.ArchivedAt != nil {
			t.Fatal("environment was not restored")
		}

		requireEnvironmentAuditEvent(
			t,
			ctx,
			client,
			id,
			f.workspaceID,
			f.adminID,
			restoreRequestID,
			audit.ActionEnvironmentRestored,
		)

		repeated, err = f.service.Restore(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil || repeated.Changed {
			t.Fatal("expected idempotent restore")
		}

		_, err = f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		previousEvents, err := client.AuditEvent.
			Query().
			Where(
				auditevent.ResourceIDEQ(id),
				auditevent.ResourceTypeEQ(
					string(audit.ResourceEnvironment),
				),
			).
			All(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if len(previousEvents) != 4 {
			t.Fatalf(
				"expected four audit events, got %d",
				len(previousEvents),
			)
		}

		deleteRequestID := uuid.New()

		deleted, err := f.service.Delete(
			logging.WithRequestID(ctx, deleteRequestID),
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
			DeleteInput{
				ConfirmationSlug: item.Slug,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if deleted.EnvironmentID != item.ID ||
			deleted.ProjectID != f.projectID.String() ||
			deleted.WorkspaceID != f.workspaceID.String() {
			t.Fatalf(
				"unexpected deletion response: %+v",
				deleted,
			)
		}

		exists, err := client.Environment.
			Query().
			Where(environment.IDEQ(id)).
			Exist(ctx)
		if err != nil || exists {
			t.Fatalf(
				"environment was not deleted: %v",
				err,
			)
		}

		for _, previous := range previousEvents {
			current, err := client.AuditEvent.Get(
				ctx,
				previous.ID,
			)
			if err != nil {
				t.Fatal("previous audit event was deleted")
			}

			if current.Action != previous.Action ||
				current.ResourceID == nil ||
				*current.ResourceID != id ||
				!current.CreatedAt.Equal(previous.CreatedAt) {
				t.Fatal("previous audit event was modified")
			}
		}

		requireEnvironmentAuditEvent(
			t,
			ctx,
			client,
			id,
			f.workspaceID,
			f.ownerID,
			deleteRequestID,
			audit.ActionEnvironmentDeleted,
		)

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			id,
			5,
		)

		_, err = f.service.Get(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if !errors.Is(err, ErrNotFound) {
			t.Fatal("deleted environment remains accessible")
		}

		_, err = f.service.Restore(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if !errors.Is(err, ErrNotFound) {
			t.Fatal("deleted environment was restored")
		}

		recreated := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			item.Slug,
		)

		if recreated.ID == item.ID {
			t.Fatal("recreated environment reused old ID")
		}
	})

	t.Run("enforces_lifecycle_permissions_and_confirmation", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		id := environmentTestID(t, item)

		_, err := f.service.Delete(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
			DeleteInput{ConfirmationSlug: item.Slug},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatal("active environment deletion was allowed")
		}

		for _, actorID := range []uuid.UUID{
			f.memberID,
			f.viewerID,
			f.outsiderID,
		} {
			_, err := f.service.Archive(
				ctx,
				actorID,
				f.workspaceID,
				f.projectID,
				id,
			)
			if !errors.Is(err, workspaces.ErrAccessDenied) {
				t.Fatalf(
					"expected access denied, got %v",
					err,
				)
			}
		}

		_, err = f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		for _, actorID := range []uuid.UUID{
			f.memberID,
			f.viewerID,
			f.outsiderID,
		} {
			_, err := f.service.Restore(
				ctx,
				actorID,
				f.workspaceID,
				f.projectID,
				id,
			)
			if !errors.Is(err, workspaces.ErrAccessDenied) {
				t.Fatalf(
					"expected access denied, got %v",
					err,
				)
			}
		}

		for _, actorID := range []uuid.UUID{
			f.adminID,
			f.memberID,
			f.viewerID,
			f.outsiderID,
		} {
			_, err := f.service.Delete(
				ctx,
				actorID,
				f.workspaceID,
				f.projectID,
				id,
				DeleteInput{
					ConfirmationSlug: item.Slug,
				},
			)
			if !errors.Is(err, workspaces.ErrAccessDenied) {
				t.Fatalf(
					"expected access denied, got %v",
					err,
				)
			}
		}

		for _, confirmation := range []string{
			"",
			"wrong",
			strings.ToUpper(item.Slug),
			" " + item.Slug,
			item.Slug + " ",
			item.Slug + "\x00",
		} {
			_, err := f.service.Delete(
				ctx,
				f.ownerID,
				f.workspaceID,
				f.projectID,
				id,
				DeleteInput{
					ConfirmationSlug: confirmation,
				},
			)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf(
					"invalid confirmation %q accepted: %v",
					confirmation,
					err,
				)
			}
		}

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			id,
			2,
		)
	})

	t.Run("archived_project_blocks_environment_mutations", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		active := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"development",
		)

		archived := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		activeID := environmentTestID(t, active)
		archivedID := environmentTestID(t, archived)

		_, err := f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			archivedID,
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.projectService.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		operations := []struct {
			name string
			run  func() error
		}{
			{
				"create",
				func() error {
					_, err := f.service.Create(
						ctx,
						f.ownerID,
						f.workspaceID,
						f.projectID,
						CreateInput{Name: "New", Slug: "new"},
					)
					return err
				},
			},
			{
				"update",
				func() error {
					_, err := f.service.Update(
						ctx,
						f.ownerID,
						f.workspaceID,
						f.projectID,
						activeID,
						UpdateInput{Name: "New", Slug: "new"},
					)
					return err
				},
			},
			{
				"archive",
				func() error {
					_, err := f.service.Archive(
						ctx,
						f.ownerID,
						f.workspaceID,
						f.projectID,
						activeID,
					)
					return err
				},
			},
			{
				"restore",
				func() error {
					_, err := f.service.Restore(
						ctx,
						f.ownerID,
						f.workspaceID,
						f.projectID,
						archivedID,
					)
					return err
				},
			},
			{
				"delete",
				func() error {
					_, err := f.service.Delete(
						ctx,
						f.ownerID,
						f.workspaceID,
						f.projectID,
						archivedID,
						DeleteInput{
							ConfirmationSlug: archived.Slug,
						},
					)
					return err
				},
			},
		}

		for _, operation := range operations {
			t.Run(operation.name, func(t *testing.T) {
				if err := operation.run(); !errors.Is(
					err,
					ErrConflict,
				) {
					t.Fatalf(
						"expected archived project conflict, got %v",
						err,
					)
				}
			})
		}

		_, err = f.service.Get(
			ctx,
			f.viewerID,
			f.workspaceID,
			f.projectID,
			activeID,
		)
		if err != nil {
			t.Fatal("archived project must remain readable")
		}

		requireEnvironmentAuditCount(
			t, ctx, client, activeID, 1,
		)

		requireEnvironmentAuditCount(
			t, ctx, client, archivedID, 2,
		)
	})

	t.Run("project_deletion_restricts_existing_environments", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		id := environmentTestID(t, item)

		_, err := f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		archivedProject, err := f.projectService.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		input := projects.DeleteInput{
			ConfirmationSlug: archivedProject.Project.Slug,
		}

		_, err = f.projectService.Delete(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			input,
		)
		if !errors.Is(err, projects.ErrConflict) {
			t.Fatalf(
				"expected project deletion conflict, got %v",
				err,
			)
		}

		err = client.Project.
			DeleteOneID(f.projectID).
			Exec(ctx)
		if !database.IsConstraintError(err) {
			t.Fatalf(
				"database did not enforce deletion restriction: %v",
				err,
			)
		}

		_, err = f.projectService.Restore(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.service.Delete(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
			DeleteInput{
				ConfirmationSlug: item.Slug,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.projectService.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		_, err = f.projectService.Delete(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			input,
		)
		if err != nil {
			t.Fatalf(
				"empty archived project deletion failed: %v",
				err,
			)
		}

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			id,
			3,
		)
	})
}

func TestEnvironmentAuditRollback(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)

	f := newEnvironmentFixture(t, ctx, client, hash)

	expectedErr := errors.New("audit persistence failed")

	var failAction audit.Action

	client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(
					ctx context.Context,
					mutation ent.Mutation,
				) (ent.Value, error) {
					event, ok := mutation.(*ent.AuditEventMutation)

					if ok && event.Op() == ent.OpCreate {
						workspaceID, hasWorkspace := event.WorkspaceID()
						action, hasAction := event.Action()

						if hasWorkspace &&
							workspaceID == f.workspaceID &&
							hasAction &&
							action == string(failAction) {
							return nil, expectedErr
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	failAction = audit.ActionEnvironmentCreated

	_, err := f.service.Create(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		CreateInput{
			Name: "Rollback",
			Slug: "rollback",
		},
	)
	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected creation rollback, got %v",
			err,
		)
	}

	items, err := f.service.List(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
	)
	if err != nil || len(items) != 0 {
		t.Fatal("failed creation was persisted")
	}

	failAction = ""

	item := createTestEnvironment(
		t, ctx, f,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		"rollback",
	)

	id := environmentTestID(t, item)

	before, err := f.service.Get(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if err != nil {
		t.Fatal(err)
	}

	failAction = audit.ActionEnvironmentUpdated

	_, err = f.service.Update(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
		UpdateInput{Name: "Changed", Slug: "changed"},
	)
	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected update rollback, got %v",
			err,
		)
	}

	failAction = audit.ActionEnvironmentArchived

	_, err = f.service.Archive(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected archive rollback, got %v",
			err,
		)
	}

	after, err := f.service.Get(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if err != nil {
		t.Fatal(err)
	}

	requireEnvironmentState(t, before, after)

	requireEnvironmentAuditCount(
		t, ctx, client, id, 1,
	)

	failAction = ""

	_, err = f.service.Archive(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if err != nil {
		t.Fatal(err)
	}

	archived, err := f.service.Get(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if err != nil {
		t.Fatal(err)
	}

	failAction = audit.ActionEnvironmentRestored

	_, err = f.service.Restore(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected restore rollback, got %v",
			err,
		)
	}

	failAction = audit.ActionEnvironmentDeleted

	_, err = f.service.Delete(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
		DeleteInput{
			ConfirmationSlug: archived.Slug,
		},
	)
	if !errors.Is(err, expectedErr) {
		t.Fatalf(
			"expected deletion rollback, got %v",
			err,
		)
	}

	current, err := f.service.Get(
		ctx,
		f.ownerID,
		f.workspaceID,
		f.projectID,
		id,
	)
	if err != nil {
		t.Fatal(err)
	}

	requireEnvironmentState(t, archived, current)

	requireEnvironmentAuditCount(
		t, ctx, client, id, 2,
	)
}

func TestEnvironmentConcurrency(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)

	t.Run("concurrent_creation_preserves_slug_uniqueness", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		start := make(chan struct{})
		outcomes := make(chan error, 2)

		for _, actorID := range []uuid.UUID{
			f.ownerID,
			f.adminID,
		} {
			go func(actorID uuid.UUID) {
				<-start

				_, err := f.service.Create(
					ctx,
					actorID,
					f.workspaceID,
					f.projectID,
					CreateInput{
						Name: "Production",
						Slug: "production",
					},
				)

				outcomes <- err
			}(actorID)
		}

		close(start)

		successful := 0

		for range 2 {
			err := <-outcomes

			if err == nil {
				successful++
			} else if !errors.Is(err, ErrConflict) {
				t.Errorf(
					"unexpected creation error: %v",
					err,
				)
			}
		}

		if successful != 1 {
			t.Fatalf(
				"expected exactly one creation, got %d",
				successful,
			)
		}

		items, err := f.service.List(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil || len(items) != 1 {
			t.Fatal("unexpected environment count")
		}

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			environmentTestID(t, items[0]),
			1,
		)
	})

	t.Run("concurrent_restore_and_delete_cannot_both_succeed", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		item := createTestEnvironment(
			t, ctx, f,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			"production",
		)

		id := environmentTestID(t, item)

		_, err := f.service.Archive(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		type outcome struct {
			changed bool
			err     error
		}

		start := make(chan struct{})
		outcomes := make(chan outcome, 2)

		go func() {
			<-start

			_, err := f.service.Delete(
				ctx,
				f.ownerID,
				f.workspaceID,
				f.projectID,
				id,
				DeleteInput{
					ConfirmationSlug: item.Slug,
				},
			)

			outcomes <- outcome{
				changed: err == nil,
				err:     err,
			}
		}()

		go func() {
			<-start

			result, err := f.service.Restore(
				ctx,
				f.adminID,
				f.workspaceID,
				f.projectID,
				id,
			)

			outcomes <- outcome{
				changed: result.Changed,
				err:     err,
			}
		}()

		close(start)

		successful := 0

		for range 2 {
			result := <-outcomes

			if result.err != nil {
				if !errors.Is(result.err, ErrConflict) &&
					!errors.Is(result.err, ErrNotFound) {
					t.Errorf(
						"unexpected lifecycle error: %v",
						result.err,
					)
				}

				continue
			}

			if !result.changed {
				t.Error("unexpected no-op mutation")
				continue
			}

			successful++
		}

		if successful != 1 {
			t.Fatalf(
				"expected one successful mutation, got %d",
				successful,
			)
		}

		requireEnvironmentAuditCount(
			t,
			ctx,
			client,
			id,
			3,
		)
	})

	t.Run("environment_creation_waits_for_project_mutation", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)

		tx, err := client.Tx(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = tx.Rollback()
		}()

		_, err = tx.Project.
			UpdateOneID(f.projectID).
			SetArchivedAt(time.Now().UTC()).
			Save(ctx)
		if err != nil {
			t.Fatal(err)
		}

		blockedCtx, cancel := context.WithTimeout(
			ctx,
			time.Second,
		)
		defer cancel()

		_, err = f.service.Create(
			blockedCtx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			CreateInput{
				Name: "Blocked",
				Slug: "blocked",
			},
		)

		if err == nil ||
			!errors.Is(blockedCtx.Err(), context.DeadlineExceeded) {
			t.Fatalf(
				"expected creation to wait for project lock, got %v",
				err,
			)
		}

		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}

		_, err = f.service.Create(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
			CreateInput{
				Name: "Blocked",
				Slug: "blocked",
			},
		)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf(
				"expected archived project conflict, got %v",
				err,
			)
		}

		items, err := f.service.List(
			ctx,
			f.ownerID,
			f.workspaceID,
			f.projectID,
		)
		if err != nil || len(items) != 0 {
			t.Fatal("blocked creation persisted an environment")
		}
	})
}
