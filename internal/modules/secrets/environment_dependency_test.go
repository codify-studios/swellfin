package secrets

import (
	"testing"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
)

func TestEnvironmentSecretDeletionDependency(t *testing.T) {
	f := newSecretFixture(t)

	scope := f.environment

	environmentService := environments.NewService(
		f.client,
		workspaces.NewService(f.client),
	)

	environmentDeleteInput := environments.DeleteInput{
		ConfirmationSlug: "test-" +
			scope.EnvironmentID.String(),
	}

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		scope,
		"ENVIRONMENT_DEPENDENCY",
		[]byte("environment-test-value"),
	)

	id := secretTestID(t, item)

	archiveEnvironment := func() {
		t.Helper()

		_, err := environmentService.Archive(
			f.ctx,
			f.ownerID,
			scope.WorkspaceID,
			scope.ProjectID,
			scope.EnvironmentID,
		)
		requireSecretError(t, err, nil)
	}

	restoreEnvironment := func() {
		t.Helper()

		_, err := environmentService.Restore(
			f.ctx,
			f.ownerID,
			scope.WorkspaceID,
			scope.ProjectID,
			scope.EnvironmentID,
		)
		requireSecretError(t, err, nil)
	}

	requireDeletionBlocked := func() {
		t.Helper()

		_, err := environmentService.Delete(
			f.ctx,
			f.ownerID,
			scope.WorkspaceID,
			scope.ProjectID,
			scope.EnvironmentID,
			environmentDeleteInput,
		)

		requireSecretError(
			t,
			err,
			environments.ErrConflict,
		)

		exists, err := f.client.Environment.
			Query().
			Where(
				environment.IDEQ(scope.EnvironmentID),
			).
			Exist(f.ctx)
		requireSecretError(t, err, nil)

		if !exists {
			t.Fatal("environment was deleted despite dependencies")
		}

		current := getTestSecret(t, f, scope, id)

		if current.ID != item.ID {
			t.Fatal("secret identity changed")
		}

		versions := getStoredVersions(t, f, id)

		if len(versions) != 1 {
			t.Fatal("environment deletion modified secret versions")
		}

		requireVersionValue(
			t,
			f,
			scope,
			versions[0],
			[]byte("environment-test-value"),
		)

		count, err := f.client.AuditEvent.
			Query().
			Where(
				auditevent.WorkspaceIDEQ(
					scope.WorkspaceID,
				),
				auditevent.ResourceIDEQ(
					scope.EnvironmentID,
				),
				auditevent.ActionEQ(
					string(audit.ActionEnvironmentDeleted),
				),
			).
			Count(f.ctx)
		requireSecretError(t, err, nil)

		if count != 0 {
			t.Fatal("rejected deletion created a success audit event")
		}
	}

	t.Log("blocking environment deletion with an active secret")

	archiveEnvironment()
	requireDeletionBlocked()

	t.Log("restoring environment before secret mutation")

	restoreEnvironment()

	_, err := f.service.Disable(
		f.ctx,
		f.adminID,
		scope,
		id,
	)
	requireSecretError(t, err, nil)

	t.Log("blocking environment deletion with a disabled secret")

	archiveEnvironment()
	requireDeletionBlocked()

	t.Log("rejecting secret deletion in archived scope")

	secretDeleteInput := DeleteInput{
		ConfirmationName: item.Name,
	}

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		id,
		secretDeleteInput,
	)
	requireSecretError(t, err, ErrConflict)

	t.Log("restoring environment and removing secret dependency")

	restoreEnvironment()

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		id,
		secretDeleteInput,
	)
	requireSecretError(t, err, nil)

	if len(getStoredVersions(t, f, id)) != 0 {
		t.Fatal("deleted secret still contains versions")
	}

	t.Log("allowing environment deletion after dependency removal")

	archiveEnvironment()

	result, err := environmentService.Delete(
		f.ctx,
		f.ownerID,
		scope.WorkspaceID,
		scope.ProjectID,
		scope.EnvironmentID,
		environmentDeleteInput,
	)
	requireSecretError(t, err, nil)

	if result.EnvironmentID != scope.EnvironmentID.String() {
		t.Fatal("unexpected environment deletion result")
	}

	exists, err := f.client.Environment.
		Query().
		Where(
			environment.IDEQ(scope.EnvironmentID),
		).
		Exist(f.ctx)
	requireSecretError(t, err, nil)

	if exists {
		t.Fatal("environment still exists")
	}

	t.Log("preserving historical secret audit events")

	requireSecretAuditCount(t, f, id, 3)
}
