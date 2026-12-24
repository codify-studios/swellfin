package environments

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func getEnvironmentForTargetTest(
	t *testing.T,
	ctx context.Context,
	f environmentFixture,
	projectID uuid.UUID,
	environmentID uuid.UUID,
) Summary {
	t.Helper()

	result, err := f.service.Get(
		ctx, f.ownerID, f.workspaceID, projectID, environmentID,
	)
	requireTargetError(t, err, nil)

	return result
}

func requireTargetBinding(t *testing.T, item Summary, targetID *uuid.UUID) {
	t.Helper()

	if targetID == nil {
		if item.DeploymentTargetID != nil {
			t.Fatalf("expected unbound environment, got %q", *item.DeploymentTargetID)
		}
		return
	}

	if item.DeploymentTargetID == nil ||
		*item.DeploymentTargetID != targetID.String() {
		t.Fatalf("expected binding to %s, got %+v", targetID, item)
	}
}

func TestEnvironmentTargetBinding(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)

	t.Run("binds replaces and unbinds with correlated audit", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		docker := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "docker", targets.ProviderDocker)
		podman := createTestTarget(t, ctx, service, f.adminID, f.workspaceID, "podman", targets.ProviderPodman)
		dockerID := targetTestID(t, docker)
		podmanID := targetTestID(t, podman)

		item := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.projectID, "production")
		id := environmentTestID(t, item)
		requireTargetBinding(t, item, nil)

		initial := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

		same, err := f.service.UnbindTarget(ctx, f.adminID, f.workspaceID, f.projectID, id)
		requireTargetError(t, err, nil)

		if same.Changed {
			t.Fatal("unbinding an unassigned environment changed state")
		}

		requireEnvironmentState(t, initial, same.Environment)
		requireEnvironmentAuditCount(t, ctx, client, id, 1)

		bindRequestID := uuid.New()
		bound, err := f.service.BindTarget(
			logging.WithRequestID(ctx, bindRequestID),
			f.ownerID, f.workspaceID, f.projectID, id, dockerID,
		)
		requireTargetError(t, err, nil)

		if !bound.Changed {
			t.Fatal("binding was not recorded as changed")
		}

		requireTargetBinding(t, bound.Environment, &dockerID)
		requireEnvironmentAuditEvent(
			t, ctx, client, id, f.workspaceID, f.ownerID,
			bindRequestID, audit.ActionEnvironmentTargetBound,
		)

		boundState := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)
		requireTargetBinding(t, boundState, &dockerID)

		repeated, err := f.service.BindTarget(
			ctx, f.adminID, f.workspaceID, f.projectID, id, dockerID,
		)
		requireTargetError(t, err, nil)

		if repeated.Changed {
			t.Fatal("identical binding unexpectedly changed environment")
		}

		requireEnvironmentState(t, boundState, repeated.Environment)
		requireEnvironmentAuditCount(t, ctx, client, id, 2)

		// Metadata editing must preserve the target reference.
		updated, err := f.service.Update(
			ctx, f.memberID, f.workspaceID, f.projectID, id,
			UpdateInput{
				Name:        "Production",
				Slug:        "production",
				Description: "Updated metadata",
			},
		)
		requireTargetError(t, err, nil)
		requireTargetBinding(t, updated.Environment, &dockerID)

		replaceRequestID := uuid.New()
		replaced, err := f.service.BindTarget(
			logging.WithRequestID(ctx, replaceRequestID),
			f.adminID, f.workspaceID, f.projectID, id, podmanID,
		)
		requireTargetError(t, err, nil)

		if !replaced.Changed {
			t.Fatal("replacement was not recorded as changed")
		}

		requireTargetBinding(t, replaced.Environment, &podmanID)
		requireEnvironmentAuditEvent(
			t, ctx, client, id, f.workspaceID, f.adminID,
			replaceRequestID, audit.ActionEnvironmentTargetBound,
		)

		list, err := f.service.List(ctx, f.viewerID, f.workspaceID, f.projectID)
		requireTargetError(t, err, nil)

		if len(list) != 1 {
			t.Fatalf("expected one environment, got %d", len(list))
		}

		requireTargetBinding(t, list[0], &podmanID)

		// Replacing the binding releases the old target.
		archivedDocker, err := service.Archive(ctx, f.ownerID, f.workspaceID, dockerID)
		requireTargetError(t, err, nil)

		if !archivedDocker.Changed {
			t.Fatal("previous target should be eligible for archival")
		}

		unbindRequestID := uuid.New()
		unbound, err := f.service.UnbindTarget(
			logging.WithRequestID(ctx, unbindRequestID),
			f.adminID, f.workspaceID, f.projectID, id,
		)
		requireTargetError(t, err, nil)

		if !unbound.Changed {
			t.Fatal("unbinding was not recorded as changed")
		}

		requireTargetBinding(t, unbound.Environment, nil)
		requireEnvironmentAuditEvent(
			t, ctx, client, id, f.workspaceID, f.adminID,
			unbindRequestID, audit.ActionEnvironmentTargetUnbound,
		)

		unboundState := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

		repeated, err = f.service.UnbindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id)
		requireTargetError(t, err, nil)

		if repeated.Changed {
			t.Fatal("repeated unbinding unexpectedly changed environment")
		}

		requireEnvironmentState(t, unboundState, repeated.Environment)

		// Creation, bind, metadata update, replacement and unbind.
		requireEnvironmentAuditCount(t, ctx, client, id, 5)
		requireTargetAuditCount(t, ctx, client, dockerID, 2)
		requireTargetAuditCount(t, ctx, client, podmanID, 1)
	})

	t.Run("enforces roles workspace boundaries and archival state", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		local := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "local", targets.ProviderDocker)
		foreign := createTestTarget(t, ctx, service, f.outsiderID, f.otherWorkspaceID, "foreign", targets.ProviderPodman)
		archived := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "archived", targets.ProviderDocker)

		localID := targetTestID(t, local)
		foreignID := targetTestID(t, foreign)
		archivedID := targetTestID(t, archived)

		_, err := service.Archive(ctx, f.adminID, f.workspaceID, archivedID)
		requireTargetError(t, err, nil)

		item := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.projectID, "primary")
		id := environmentTestID(t, item)

		sibling := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.siblingID, "sibling")
		siblingID := environmentTestID(t, sibling)

		other := createTestEnvironment(t, ctx, f, f.outsiderID, f.otherWorkspaceID, f.otherProjectID, "foreign")
		otherID := environmentTestID(t, other)

		before := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

		for _, test := range []struct {
			name          string
			actorID       uuid.UUID
			workspaceID   uuid.UUID
			projectID     uuid.UUID
			environmentID uuid.UUID
			targetID      uuid.UUID
			want          error
		}{
			{"member", f.memberID, f.workspaceID, f.projectID, id, localID, workspaces.ErrAccessDenied},
			{"viewer", f.viewerID, f.workspaceID, f.projectID, id, localID, workspaces.ErrAccessDenied},
			{"outsider", f.outsiderID, f.workspaceID, f.projectID, id, localID, workspaces.ErrAccessDenied},
			{"missing actor", uuid.Nil, f.workspaceID, f.projectID, id, localID, ErrInvalidInput},
			{"missing workspace", f.ownerID, uuid.Nil, f.projectID, id, localID, ErrInvalidInput},
			{"missing project", f.ownerID, f.workspaceID, uuid.Nil, id, localID, ErrInvalidInput},
			{"missing environment", f.ownerID, f.workspaceID, f.projectID, uuid.Nil, localID, ErrInvalidInput},
			{"missing target", f.ownerID, f.workspaceID, f.projectID, id, uuid.Nil, ErrInvalidInput},
			{"unknown target", f.ownerID, f.workspaceID, f.projectID, id, uuid.New(), ErrNotFound},
			{"foreign target", f.ownerID, f.workspaceID, f.projectID, id, foreignID, ErrNotFound},
			{"archived target", f.ownerID, f.workspaceID, f.projectID, id, archivedID, ErrConflict},
			{"wrong project", f.ownerID, f.workspaceID, f.projectID, siblingID, localID, ErrNotFound},
			{"foreign project", f.ownerID, f.workspaceID, f.otherProjectID, otherID, localID, ErrNotFound},
			{"foreign environment", f.ownerID, f.workspaceID, f.projectID, otherID, localID, ErrNotFound},
			{"foreign workspace viewer", f.ownerID, f.otherWorkspaceID, f.otherProjectID, otherID, foreignID, workspaces.ErrAccessDenied},
			{"foreign owner uses local target", f.outsiderID, f.otherWorkspaceID, f.otherProjectID, otherID, localID, ErrNotFound},
		} {
			t.Run(test.name, func(t *testing.T) {
				_, err := f.service.BindTarget(
					ctx, test.actorID, test.workspaceID, test.projectID,
					test.environmentID, test.targetID,
				)
				requireTargetError(t, err, test.want)
			})
		}

		requireEnvironmentState(t, before, getEnvironmentForTargetTest(t, ctx, f, f.projectID, id))
		requireEnvironmentAuditCount(t, ctx, client, id, 1)
		requireEnvironmentAuditCount(t, ctx, client, siblingID, 1)
		requireEnvironmentAuditCount(t, ctx, client, otherID, 1)

		_, err = f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id, localID)
		requireTargetError(t, err, nil)

		bound := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

		for _, actor := range []uuid.UUID{f.memberID, f.viewerID, f.outsiderID} {
			_, err := f.service.UnbindTarget(ctx, actor, f.workspaceID, f.projectID, id)
			requireTargetError(t, err, workspaces.ErrAccessDenied)
		}

		_, err = f.service.UnbindTarget(ctx, f.ownerID, f.workspaceID, f.siblingID, id)
		requireTargetError(t, err, ErrNotFound)

		requireEnvironmentState(t, bound, getEnvironmentForTargetTest(t, ctx, f, f.projectID, id))
		requireEnvironmentAuditCount(t, ctx, client, id, 2)

		_, err = f.service.Archive(ctx, f.ownerID, f.workspaceID, f.projectID, id)
		requireTargetError(t, err, nil)

		_, err = f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id, localID)
		requireTargetError(t, err, ErrConflict)

		_, err = f.service.UnbindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id)
		requireTargetError(t, err, ErrConflict)

		archivedEnvironment := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)
		requireTargetBinding(t, archivedEnvironment, &localID)
		requireEnvironmentAuditCount(t, ctx, client, id, 3)

		_, err = f.service.Restore(ctx, f.ownerID, f.workspaceID, f.projectID, id)
		requireTargetError(t, err, nil)

		_, err = f.projectService.Archive(ctx, f.ownerID, f.workspaceID, f.projectID)
		requireTargetError(t, err, nil)

		_, err = f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id, localID)
		requireTargetError(t, err, ErrConflict)

		_, err = f.service.UnbindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id)
		requireTargetError(t, err, ErrConflict)
		requireEnvironmentAuditCount(t, ctx, client, id, 4)
	})

	t.Run("blocks target archival while any environment references it", func(t *testing.T) {
		f := newEnvironmentFixture(t, ctx, client, hash)
		service := targetServiceForTest(f)

		target := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "shared", targets.ProviderPodman)
		targetID := targetTestID(t, target)

		a := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.projectID, "primary")
		b := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.siblingID, "sibling")
		aID := environmentTestID(t, a)
		bID := environmentTestID(t, b)

		_, err := f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, aID, targetID)
		requireTargetError(t, err, nil)

		_, err = f.service.BindTarget(ctx, f.adminID, f.workspaceID, f.siblingID, bID, targetID)
		requireTargetError(t, err, nil)

		before := getTestTarget(t, ctx, service, f, targetID)

		_, err = service.Archive(ctx, f.ownerID, f.workspaceID, targetID)
		requireTargetError(t, err, targets.ErrConflict)

		// Verify that the database also rejects direct deletion while
		// a reference exists. No production deletion method is exposed.
		err = client.DeploymentTarget.DeleteOneID(targetID).Exec(ctx)
		if !database.IsConstraintError(err) {
			t.Fatalf("expected foreign-key restriction, got %v", err)
		}

		_, err = f.service.Archive(ctx, f.ownerID, f.workspaceID, f.projectID, aID)
		requireTargetError(t, err, nil)

		_, err = f.service.UnbindTarget(ctx, f.adminID, f.workspaceID, f.siblingID, bID)
		requireTargetError(t, err, nil)

		// Archived environments retain their stored association.
		_, err = service.Archive(ctx, f.ownerID, f.workspaceID, targetID)
		requireTargetError(t, err, targets.ErrConflict)

		requireTargetState(t, before, getTestTarget(t, ctx, service, f, targetID))
		requireTargetAuditCount(t, ctx, client, targetID, 1)

		_, err = f.service.Restore(ctx, f.ownerID, f.workspaceID, f.projectID, aID)
		requireTargetError(t, err, nil)

		_, err = f.service.UnbindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, aID)
		requireTargetError(t, err, nil)

		archived, err := service.Archive(ctx, f.adminID, f.workspaceID, targetID)
		requireTargetError(t, err, nil)

		if !archived.Changed || archived.Target.ArchivedAt == nil {
			t.Fatal("unreferenced target was not archived")
		}

		_, err = f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, aID, targetID)
		requireTargetError(t, err, ErrConflict)

		_, err = service.Restore(ctx, f.adminID, f.workspaceID, targetID)
		requireTargetError(t, err, nil)

		bound, err := f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, aID, targetID)
		requireTargetError(t, err, nil)
		requireTargetBinding(t, bound.Environment, &targetID)

		requireTargetAuditCount(t, ctx, client, targetID, 3)
	})
}

func TestEnvironmentTargetBindingAuditRollback(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)
	f := newEnvironmentFixture(t, ctx, client, hash)
	service := targetServiceForTest(f)

	item := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.projectID, "production")
	id := environmentTestID(t, item)

	target := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "target", targets.ProviderDocker)
	targetID := targetTestID(t, target)

	other := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, "replacement", targets.ProviderPodman)
	otherID := targetTestID(t, other)

	expectedErr := errors.New("environment binding audit persistence failed")
	var failAction audit.Action

	installTargetAuditFailure(client, &failAction, expectedErr)

	initial := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

	failAction = audit.ActionEnvironmentTargetBound

	_, err := f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id, targetID)
	requireTargetError(t, err, expectedErr)
	requireEnvironmentState(t, initial, getEnvironmentForTargetTest(t, ctx, f, f.projectID, id))
	requireEnvironmentAuditCount(t, ctx, client, id, 1)

	failAction = ""

	_, err = f.service.BindTarget(ctx, f.adminID, f.workspaceID, f.projectID, id, targetID)
	requireTargetError(t, err, nil)

	bound := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

	failAction = audit.ActionEnvironmentTargetBound

	_, err = f.service.BindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id, otherID)
	requireTargetError(t, err, expectedErr)
	requireEnvironmentState(t, bound, getEnvironmentForTargetTest(t, ctx, f, f.projectID, id))

	failAction = audit.ActionEnvironmentTargetUnbound

	_, err = f.service.UnbindTarget(ctx, f.ownerID, f.workspaceID, f.projectID, id)
	requireTargetError(t, err, expectedErr)
	requireEnvironmentState(t, bound, getEnvironmentForTargetTest(t, ctx, f, f.projectID, id))
	requireEnvironmentAuditCount(t, ctx, client, id, 2)

	// A failed unbind has not released the original target.
	_, err = service.Archive(ctx, f.ownerID, f.workspaceID, targetID)
	requireTargetError(t, err, targets.ErrConflict)
}

func TestDeploymentTargetConcurrentArchiveAndBinding(t *testing.T) {
	ctx, client, hash := openEnvironmentTest(t)
	f := newEnvironmentFixture(t, ctx, client, hash)
	service := targetServiceForTest(f)

	// Exercise concurrent state transitions against real PostgreSQL.
	// Either the binding or the archive can win, but never both.
	for i := 0; i < 12; i++ {
		t.Run(fmt.Sprintf("attempt_%02d", i), func(t *testing.T) {
			slug := fmt.Sprintf("race-%d", i)

			target := createTestTarget(t, ctx, service, f.ownerID, f.workspaceID, slug, targets.ProviderDocker)
			targetID := targetTestID(t, target)

			item := createTestEnvironment(t, ctx, f, f.ownerID, f.workspaceID, f.projectID, slug)
			id := environmentTestID(t, item)

			start := make(chan struct{})
			bindErr := make(chan error, 1)
			archiveErr := make(chan error, 1)

			go func() {
				<-start

				_, err := f.service.BindTarget(
					ctx, f.ownerID, f.workspaceID, f.projectID, id, targetID,
				)
				bindErr <- err
			}()

			go func() {
				<-start

				_, err := service.Archive(ctx, f.adminID, f.workspaceID, targetID)
				archiveErr <- err
			}()

			close(start)

			bErr, aErr := <-bindErr, <-archiveErr

			currentTarget := getTestTarget(t, ctx, service, f, targetID)
			currentEnvironment := getEnvironmentForTargetTest(t, ctx, f, f.projectID, id)

			switch {
			case bErr == nil && errors.Is(aErr, targets.ErrConflict):
				if currentTarget.ArchivedAt != nil {
					t.Fatal("bound target unexpectedly archived")
				}

				requireTargetBinding(t, currentEnvironment, &targetID)
				requireEnvironmentAuditCount(t, ctx, client, id, 2)
				requireTargetAuditCount(t, ctx, client, targetID, 1)

			case aErr == nil && errors.Is(bErr, ErrConflict):
				if currentTarget.ArchivedAt == nil {
					t.Fatal("archive succeeded but target remained active")
				}

				requireTargetBinding(t, currentEnvironment, nil)
				requireEnvironmentAuditCount(t, ctx, client, id, 1)
				requireTargetAuditCount(t, ctx, client, targetID, 2)

			default:
				t.Fatalf("expected exactly one successful mutation; bind=%v archive=%v", bErr, aErr)
			}
		})
	}
}
