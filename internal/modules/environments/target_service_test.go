package environments

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/deploymenttarget"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func targetServiceForTest(f environmentFixture) *targets.Service {
	return targets.NewService(f.client, workspaces.NewService(f.client))
}

func createTestTarget(
	t *testing.T,
	ctx context.Context,
	service *targets.Service,
	actorID uuid.UUID,
	workspaceID uuid.UUID,
	slug string,
	provider targets.Provider,
) targets.Summary {
	t.Helper()

	result, err := service.Create(
		ctx,
		actorID,
		workspaceID,
		targets.CreateInput{
			Name:        slug,
			Slug:        slug,
			Description: "Integration test target",
			Provider:    provider,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func targetTestID(t *testing.T, item targets.Summary) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(item.ID)
	if err != nil || id == uuid.Nil {
		t.Fatalf("invalid deployment target ID: %q", item.ID)
	}

	return id
}

func requireTargetError(t *testing.T, err, want error) {
	t.Helper()

	if want == nil {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}

	if !errors.Is(err, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
}

func requireTargetAuditCount(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	targetID uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := client.AuditEvent.Query().
		Where(
			auditevent.ResourceIDEQ(targetID),
			auditevent.ResourceTypeEQ(string(audit.ResourceTarget)),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf("expected %d target audit events, got %d", expected, count)
	}
}

func requireTargetAuditEvent(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	targetID uuid.UUID,
	workspaceID uuid.UUID,
	actorID uuid.UUID,
	requestID uuid.UUID,
	action audit.Action,
) {
	t.Helper()

	count, err := client.AuditEvent.Query().
		Where(
			auditevent.ResourceIDEQ(targetID),
			auditevent.ResourceTypeEQ(string(audit.ResourceTarget)),
			auditevent.WorkspaceIDEQ(workspaceID),
			auditevent.ActorIDEQ(actorID),
			auditevent.ActorTypeEQ(auditevent.ActorTypeUser),
			auditevent.ActionEQ(string(action)),
			auditevent.RequestIDEQ(requestID),
			auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one correlated %s audit event, got %d", action, count)
	}
}

func requireTargetState(t *testing.T, expected, actual targets.Summary) {
	t.Helper()

	if expected.ID != actual.ID ||
		expected.WorkspaceID != actual.WorkspaceID ||
		expected.Name != actual.Name ||
		expected.Slug != actual.Slug ||
		expected.Description != actual.Description ||
		expected.Provider != actual.Provider ||
		!expected.CreatedAt.Equal(actual.CreatedAt) ||
		!expected.UpdatedAt.Equal(actual.UpdatedAt) {
		t.Fatalf("unexpected target state: expected %+v, got %+v", expected, actual)
	}

	if (expected.ArchivedAt == nil) != (actual.ArchivedAt == nil) {
		t.Fatal("unexpected target archival state")
	}

	if expected.ArchivedAt != nil && !expected.ArchivedAt.Equal(*actual.ArchivedAt) {
		t.Fatal("unexpected target archival timestamp")
	}
}

func getTestTarget(
	t *testing.T,
	ctx context.Context,
	service *targets.Service,
	f environmentFixture,
	targetID uuid.UUID,
) targets.Summary {
	t.Helper()

	result, err := service.Get(ctx, f.ownerID, f.workspaceID, targetID)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func TestDeploymentTargetService(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)

	t.Run("authorizes reads and provider catalog", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		z := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "z-docker", targets.ProviderDocker)
		a := createTestTarget(t, ctx, service, f.adminID, f.workspaceID, "a-podman", targets.ProviderPodman)
		foreign := createTestTarget(t, ctx, service, f.outsiderID, f.otherWorkspaceID, "foreign", targets.ProviderDocker)

		zID := targetTestID(t, z)
		foreignID := targetTestID(t, foreign)

		for _, reader := range []struct {
			name string
			id   uuid.UUID
		}{
			{"owner", f.ownerID},
			{"admin", f.adminID},
			{"member", f.memberID},
			{"viewer", f.viewerID},
		} {
			t.Run(reader.name, func(t *testing.T) {
				items, err := service.List(ctx, reader.id, f.workspaceID)
				requireTargetError(t, err, nil)

				if len(items) != 2 || items[0].ID != a.ID || items[1].ID != z.ID {
					t.Fatalf("unexpected target list: %+v", items)
				}

				item, err := service.Get(ctx, reader.id, f.workspaceID, zID)
				requireTargetError(t, err, nil)

				if item.ID != z.ID || item.Provider != targets.ProviderDocker {
					t.Fatalf("unexpected target: %+v", item)
				}

				catalog, err := service.ListProviders(ctx, reader.id, f.workspaceID)
				requireTargetError(t, err, nil)

				if len(catalog) != 2 ||
					catalog[0].ID != targets.ProviderDocker ||
					catalog[1].ID != targets.ProviderPodman {
					t.Fatalf("unexpected provider catalog: %+v", catalog)
				}
			})
		}

		_, err := service.List(ctx, f.outsiderID, f.workspaceID)
		requireTargetError(t, err, workspaces.ErrAccessDenied)

		_, err = service.ListArchived(ctx, f.outsiderID, f.workspaceID)
		requireTargetError(t, err, workspaces.ErrAccessDenied)

		_, err = service.ListProviders(ctx, f.outsiderID, f.workspaceID)
		requireTargetError(t, err, workspaces.ErrAccessDenied)

		_, err = service.Get(ctx, f.outsiderID, f.workspaceID, zID)
		requireTargetError(t, err, workspaces.ErrAccessDenied)

		_, err = service.Get(ctx, f.ownerID, f.workspaceID, foreignID)
		requireTargetError(t, err, targets.ErrNotFound)

		_, err = service.Get(ctx, f.ownerID, f.workspaceID, uuid.New())
		requireTargetError(t, err, targets.ErrNotFound)

		_, err = service.Get(ctx, f.ownerID, f.workspaceID, uuid.Nil)
		requireTargetError(t, err, targets.ErrInvalidInput)

		_, err = service.List(ctx, uuid.Nil, f.workspaceID)
		requireTargetError(t, err, targets.ErrInvalidInput)

		_, err = service.List(ctx, f.ownerID, uuid.Nil)
		requireTargetError(t, err, targets.ErrInvalidInput)

		// The owner is a viewer of the second workspace, not a global owner.
		item, err := service.Get(ctx, f.ownerID, f.otherWorkspaceID, foreignID)
		requireTargetError(t, err, nil)

		if item.ID != foreign.ID {
			t.Fatal("authorized foreign-workspace read returned wrong target")
		}

		_, err = client.WorkspaceMembership.Delete().
			Where(
				workspacemembership.WorkspaceIDEQ(f.workspaceID),
				workspacemembership.UserIDEQ(f.viewerID),
			).
			Exec(ctx)
		requireTargetError(t, err, nil)

		_, err = service.Get(ctx, f.viewerID, f.workspaceID, zID)
		requireTargetError(t, err, workspaces.ErrAccessDenied)

		requireTargetAuditCount(t, ctx, client, zID, 1)
	})

	t.Run("creates normalized metadata and correlated audit", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		requestID := uuid.New()
		requestCtx := logging.WithRequestID(ctx, requestID)

		input := targets.CreateInput{
			Name:        "  Production target  ",
			Slug:        "  PRODUCTION  ",
			Description: "  Main host  ",
			Provider:    targets.ProviderDocker,
		}

		item, err := service.Create(requestCtx, f.ownerID, f.workspaceID, input)
		requireTargetError(t, err, nil)

		id := targetTestID(t, item)

		if item.WorkspaceID != f.workspaceID.String() ||
			item.Name != "Production target" ||
			item.Slug != "production" ||
			item.Description != "Main host" ||
			item.Provider != targets.ProviderDocker ||
			item.ArchivedAt != nil ||
			item.CreatedAt.IsZero() ||
			item.UpdatedAt.IsZero() {
			t.Fatalf("unexpected created target: %+v", item)
		}

		requireTargetAuditEvent(t, ctx, client, id, f.workspaceID, f.ownerID, requestID, audit.ActionTargetCreated)

		_, err = service.Create(ctx, f.adminID, f.workspaceID, input)
		requireTargetError(t, err, targets.ErrConflict)

		// The same slug is legal in a different workspace.
		other, err := service.Create(ctx, f.outsiderID, f.otherWorkspaceID, input)
		requireTargetError(t, err, nil)

		if other.ID == item.ID || other.Slug != item.Slug {
			t.Fatal("workspace slug uniqueness is incorrect")
		}

		for _, test := range []struct {
			name      string
			userID    uuid.UUID
			workspace uuid.UUID
			want      error
		}{
			{"member", f.memberID, f.workspaceID, workspaces.ErrAccessDenied},
			{"viewer", f.viewerID, f.workspaceID, workspaces.ErrAccessDenied},
			{"outsider", f.outsiderID, f.workspaceID, workspaces.ErrAccessDenied},
			{"foreign workspace viewer", f.ownerID, f.otherWorkspaceID, workspaces.ErrAccessDenied},
			{"missing actor", uuid.Nil, f.workspaceID, targets.ErrInvalidInput},
			{"missing workspace", f.ownerID, uuid.Nil, targets.ErrInvalidInput},
		} {
			t.Run(test.name, func(t *testing.T) {
				_, err := service.Create(ctx, test.userID, test.workspace, targets.CreateInput{
					Name:     "Denied",
					Slug:     "denied",
					Provider: targets.ProviderPodman,
				})
				requireTargetError(t, err, test.want)
			})
		}

		for _, invalid := range []targets.CreateInput{
			{Name: "", Slug: "valid", Provider: targets.ProviderDocker},
			{Name: "Valid", Slug: "not_valid", Provider: targets.ProviderDocker},
			{Name: "Valid", Slug: "valid", Provider: "kubernetes"},
			{Name: "Valid", Slug: "valid", Description: strings.Repeat("x", 1001), Provider: targets.ProviderPodman},
		} {
			_, err := service.Create(ctx, f.ownerID, f.workspaceID, invalid)
			requireTargetError(t, err, targets.ErrInvalidInput)
		}

		items, err := service.List(ctx, f.ownerID, f.workspaceID)
		requireTargetError(t, err, nil)

		if len(items) != 1 || items[0].ID != item.ID {
			t.Fatalf("failed create unexpectedly persisted a target: %+v", items)
		}

		requireTargetAuditCount(t, ctx, client, id, 1)
	})

	t.Run("updates metadata transactionally without changing provider", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		item := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "primary", targets.ProviderPodman)
		id := targetTestID(t, item)
		before := getTestTarget(t, ctx, service, f, id)

		same, err := service.Update(ctx, f.adminID, f.workspaceID, id, targets.UpdateInput{
			Name:        "  primary ",
			Slug:        " PRIMARY ",
			Description: " Integration test target ",
		})
		requireTargetError(t, err, nil)

		if same.Changed {
			t.Fatal("normalized no-op unexpectedly changed target")
		}

		requireTargetState(t, before, same.Target)
		requireTargetAuditCount(t, ctx, client, id, 1)

		requestID := uuid.New()

		result, err := service.Update(
			logging.WithRequestID(ctx, requestID),
			f.adminID,
			f.workspaceID,
			id,
			targets.UpdateInput{
				Name:        "Production",
				Slug:        "production",
				Description: "Updated",
			},
		)
		requireTargetError(t, err, nil)

		if !result.Changed ||
			result.Target.Name != "Production" ||
			result.Target.Slug != "production" ||
			result.Target.Description != "Updated" ||
			result.Target.Provider != targets.ProviderPodman ||
			result.Target.ID != before.ID ||
			result.Target.WorkspaceID != before.WorkspaceID {
			t.Fatalf("unexpected update result: %+v", result)
		}

		requireTargetAuditEvent(t, ctx, client, id, f.workspaceID, f.adminID, requestID, audit.ActionTargetUpdated)
		after := getTestTarget(t, ctx, service, f, id)

		createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "reserved", targets.ProviderDocker)

		_, err = service.Update(ctx, f.ownerID, f.workspaceID, id, targets.UpdateInput{
			Name: "Duplicate",
			Slug: "reserved",
		})
		requireTargetError(t, err, targets.ErrConflict)

		for _, actor := range []uuid.UUID{f.memberID, f.viewerID, f.outsiderID} {
			_, err := service.Update(ctx, actor, f.workspaceID, id, targets.UpdateInput{
				Name: "Denied",
				Slug: "denied",
			})
			requireTargetError(t, err, workspaces.ErrAccessDenied)
		}

		foreign := createTestTarget(t, ctx, service, f.outsiderID, f.otherWorkspaceID, "foreign", targets.ProviderDocker)

		_, err = service.Update(ctx, f.ownerID, f.workspaceID, targetTestID(t, foreign), targets.UpdateInput{
			Name: "Denied",
			Slug: "denied",
		})
		requireTargetError(t, err, targets.ErrNotFound)

		_, err = service.Update(ctx, f.ownerID, f.workspaceID, uuid.New(), targets.UpdateInput{
			Name: "Missing",
			Slug: "missing",
		})
		requireTargetError(t, err, targets.ErrNotFound)

		_, err = service.Update(ctx, f.ownerID, f.workspaceID, id, targets.UpdateInput{Name: "Invalid"})
		requireTargetError(t, err, targets.ErrInvalidInput)

		requireTargetState(t, after, getTestTarget(t, ctx, service, f, id))
		requireTargetAuditCount(t, ctx, client, id, 2)
	})

	t.Run("archives and restores targets safely", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		item := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "archive", targets.ProviderDocker)
		id := targetTestID(t, item)

		for _, actor := range []uuid.UUID{f.memberID, f.viewerID, f.outsiderID} {
			_, err := service.Archive(ctx, actor, f.workspaceID, id)
			requireTargetError(t, err, workspaces.ErrAccessDenied)

			_, err = service.Restore(ctx, actor, f.workspaceID, id)
			requireTargetError(t, err, workspaces.ErrAccessDenied)
		}

		foreign := createTestTarget(t, ctx, service, f.outsiderID, f.otherWorkspaceID, "foreign", targets.ProviderDocker)
		foreignID := targetTestID(t, foreign)

		_, err := service.Archive(ctx, f.ownerID, f.workspaceID, foreignID)
		requireTargetError(t, err, targets.ErrNotFound)

		_, err = service.Restore(ctx, f.ownerID, f.workspaceID, foreignID)
		requireTargetError(t, err, targets.ErrNotFound)

		requestID := uuid.New()

		archived, err := service.Archive(logging.WithRequestID(ctx, requestID), f.adminID, f.workspaceID, id)
		requireTargetError(t, err, nil)

		if !archived.Changed || archived.Target.ArchivedAt == nil {
			t.Fatalf("expected archived target, got %+v", archived)
		}

		requireTargetAuditEvent(t, ctx, client, id, f.workspaceID, f.adminID, requestID, audit.ActionTargetArchived)
		archivedState := getTestTarget(t, ctx, service, f, id)

		repeated, err := service.Archive(ctx, f.ownerID, f.workspaceID, id)
		requireTargetError(t, err, nil)

		if repeated.Changed {
			t.Fatal("repeated archive unexpectedly changed target")
		}

		requireTargetState(t, archivedState, repeated.Target)

		for _, actor := range []uuid.UUID{f.ownerID, f.adminID, f.memberID, f.viewerID} {
			active, err := service.List(ctx, actor, f.workspaceID)
			requireTargetError(t, err, nil)

			archivedItems, err := service.ListArchived(ctx, actor, f.workspaceID)
			requireTargetError(t, err, nil)

			if len(active) != 0 || len(archivedItems) != 1 || archivedItems[0].ID != item.ID {
				t.Fatalf("incorrect active/archived filtering: %+v / %+v", active, archivedItems)
			}

			record, err := service.Get(ctx, actor, f.workspaceID, id)
			requireTargetError(t, err, nil)
			requireTargetState(t, archivedState, record)
		}

		_, err = service.Update(ctx, f.ownerID, f.workspaceID, id, targets.UpdateInput{
			Name: "Archived",
			Slug: "archived",
		})
		requireTargetError(t, err, targets.ErrConflict)

		_, err = service.Create(ctx, f.ownerID, f.workspaceID, targets.CreateInput{
			Name:     "Reserved",
			Slug:     "archive",
			Provider: targets.ProviderPodman,
		})
		requireTargetError(t, err, targets.ErrConflict)

		requireTargetAuditCount(t, ctx, client, id, 2)

		restoreRequestID := uuid.New()
		restored, err := service.Restore(logging.WithRequestID(ctx, restoreRequestID), f.ownerID, f.workspaceID, id)
		requireTargetError(t, err, nil)

		if !restored.Changed || restored.Target.ArchivedAt != nil {
			t.Fatalf("expected restored target, got %+v", restored)
		}

		requireTargetAuditEvent(t, ctx, client, id, f.workspaceID, f.ownerID, restoreRequestID, audit.ActionTargetRestored)

		restoredState := getTestTarget(t, ctx, service, f, id)

		repeated, err = service.Restore(ctx, f.adminID, f.workspaceID, id)
		requireTargetError(t, err, nil)

		if repeated.Changed {
			t.Fatal("repeated restore unexpectedly changed target")
		}

		requireTargetState(t, restoredState, repeated.Target)
		requireTargetAuditCount(t, ctx, client, id, 3)
	})
}

// installTargetAuditFailure is scoped to the test's own Ent client. It
// rejects selected audit creates, while fixture cleanup deletes still work.
func installTargetAuditFailure(
	client *ent.Client,
	failAction *audit.Action,
	expected error,
) {
	client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
					if event, ok := mutation.(*ent.AuditEventMutation); ok {
						if action, exists := event.Action(); exists &&
							*failAction != "" &&
							action == string(*failAction) {
							return nil, expected
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)
}

func TestDeploymentTargetAuditRollback(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)
	f := newEnvironmentFixture(t, ctx, client, hash)
	service := targetServiceForTest(f)

	expectedErr := errors.New("deployment target audit persistence failed")
	var failAction audit.Action

	installTargetAuditFailure(client, &failAction, expectedErr)

	failAction = audit.ActionTargetCreated

	_, err := service.Create(ctx, f.ownerID, f.workspaceID, targets.CreateInput{
		Name:     "Rollback",
		Slug:     "rollback",
		Provider: targets.ProviderDocker,
	})
	requireTargetError(t, err, expectedErr)

	count, err := client.DeploymentTarget.Query().
		Where(deploymenttarget.WorkspaceIDEQ(f.workspaceID)).
		Count(ctx)
	requireTargetError(t, err, nil)

	if count != 0 {
		t.Fatal("target creation survived failed audit")
	}

	failAction = ""
	item := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "rollback", targets.ProviderDocker)
	id := targetTestID(t, item)
	active := getTestTarget(t, ctx, service, f, id)

	failAction = audit.ActionTargetUpdated
	_, err = service.Update(ctx, f.ownerID, f.workspaceID, id, targets.UpdateInput{
		Name: "Changed",
		Slug: "changed",
	})
	requireTargetError(t, err, expectedErr)

	requireTargetState(t, active, getTestTarget(t, ctx, service, f, id))

	failAction = audit.ActionTargetArchived
	_, err = service.Archive(ctx, f.ownerID, f.workspaceID, id)
	requireTargetError(t, err, expectedErr)
	requireTargetState(t, active, getTestTarget(t, ctx, service, f, id))
	requireTargetAuditCount(t, ctx, client, id, 1)

	failAction = ""
	_, err = service.Archive(ctx, f.ownerID, f.workspaceID, id)
	requireTargetError(t, err, nil)

	archived := getTestTarget(t, ctx, service, f, id)

	failAction = audit.ActionTargetRestored
	_, err = service.Restore(ctx, f.ownerID, f.workspaceID, id)
	requireTargetError(t, err, expectedErr)
	requireTargetState(t, archived, getTestTarget(t, ctx, service, f, id))
	requireTargetAuditCount(t, ctx, client, id, 2)
}
