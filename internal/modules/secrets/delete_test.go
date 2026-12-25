package secrets

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func TestSecretDelete(t *testing.T) {
	f := newSecretFixture(t)

	scope := f.workspace

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		scope,
		"DELETE_TEST",
		[]byte("first-test-value"),
	)

	id := secretTestID(t, item)

	_, err := f.service.UpdateValue(
		f.ctx,
		f.ownerID,
		scope,
		id,
		UpdateValueInput{
			Value: []byte("second-test-value"),
		},
	)
	requireSecretError(t, err, nil)

	input := DeleteInput{
		ConfirmationName: item.Name,
	}

	t.Log("rejecting active secret deletion")

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		id,
		input,
	)
	requireSecretError(t, err, ErrConflict)

	requireSecretAuditCount(t, f, id, 2)

	t.Log("disabling secret through administrator")

	_, err = f.service.Disable(
		f.ctx,
		f.adminID,
		scope,
		id,
	)
	requireSecretError(t, err, nil)

	t.Log("rejecting unauthorized deletion")

	actors := []struct {
		name string
		id   uuid.UUID
	}{
		{"admin", f.adminID},
		{"member", f.memberID},
		{"viewer", f.viewerID},
		{"outsider", f.outsiderID},
	}

	for _, actor := range actors {
		t.Run(actor.name, func(t *testing.T) {
			_, err := f.service.Delete(
				f.ctx,
				actor.id,
				scope,
				id,
				input,
			)

			requireSecretError(
				t,
				err,
				workspaces.ErrAccessDenied,
			)
		})
	}

	t.Log("rejecting invalid confirmation")

	for _, confirmation := range []string{
		"",
		"delete_test",
		"DELETE_TEST ",
		"WRONG_NAME",
	} {
		_, err := f.service.Delete(
			f.ctx,
			f.ownerID,
			scope,
			id,
			DeleteInput{
				ConfirmationName: confirmation,
			},
		)

		requireSecretError(t, err, ErrInvalidInput)
	}

	t.Log("rejecting missing ID and mismatched scope")

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		uuid.Nil,
		input,
	)
	requireSecretError(t, err, ErrInvalidInput)

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
		input,
	)
	requireSecretError(t, err, ErrNotFound)

	_, err = f.service.Delete(
		f.ctx,
		f.outsiderID,
		Scope{
			WorkspaceID: f.foreign.WorkspaceID,
		},
		id,
		input,
	)
	requireSecretError(t, err, ErrNotFound)

	versions := getStoredVersions(t, f, id)

	if len(versions) != 2 {
		t.Fatal("rejected deletion modified secret versions")
	}

	requireSecretAuditCount(t, f, id, 3)

	t.Log("deleting without an encryption provider")

	// Deletion must not depend on key availability.
	service := NewService(f.client, nil)

	requestID := uuid.New()

	ctx := logging.WithRequestID(
		f.ctx,
		requestID,
	)

	result, err := service.Delete(
		ctx,
		f.ownerID,
		scope,
		id,
		input,
	)
	requireSecretError(t, err, nil)

	if result.SecretID != id.String() ||
		result.WorkspaceID != scope.WorkspaceID.String() {
		t.Fatal("unexpected deletion result")
	}

	t.Log("verifying permanent deletion")

	_, err = f.service.Get(
		f.ctx,
		f.ownerID,
		scope,
		id,
	)
	requireSecretError(t, err, ErrNotFound)

	if len(getStoredVersions(t, f, id)) != 0 {
		t.Fatal("deleted secret still contains versions")
	}

	items, err := f.service.List(
		f.ctx,
		f.ownerID,
		scope,
	)
	requireSecretError(t, err, nil)

	if len(items) != 0 {
		t.Fatal("deleted secret is still listed")
	}

	t.Log("preserving historical audit events")

	requireSecretAuditCount(t, f, id, 4)

	requireSecretAuditEvent(
		t,
		f,
		scope,
		id,
		f.ownerID,
		requestID,
		audit.ActionSecretDeleted,
	)

	t.Log("rejecting repeated deletion")

	_, err = service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		id,
		input,
	)
	requireSecretError(t, err, ErrNotFound)

	requireSecretAuditCount(t, f, id, 4)

	t.Log("releasing secret name after deletion")

	recreated := createTestSecret(
		t,
		f,
		f.ownerID,
		scope,
		item.Name,
		[]byte("replacement-test-value"),
	)

	if recreated.ID == item.ID ||
		recreated.LatestVersion != 1 {
		t.Fatal("recreated secret reused historical identity")
	}
}

func TestSecretDeleteRollback(t *testing.T) {
	f := newSecretFixture(t)

	scope := f.environment

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		scope,
		"ROLLBACK_DELETE",
		[]byte("first-test-value"),
	)

	id := secretTestID(t, item)

	_, err := f.service.UpdateValue(
		f.ctx,
		f.ownerID,
		scope,
		id,
		UpdateValueInput{
			Value: []byte("second-test-value"),
		},
	)
	requireSecretError(t, err, nil)

	_, err = f.service.Disable(
		f.ctx,
		f.ownerID,
		scope,
		id,
	)
	requireSecretError(t, err, nil)

	failAudit := false

	f.client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(
					ctx context.Context,
					mutation ent.Mutation,
				) (ent.Value, error) {
					if failAudit {
						return nil, errors.New(
							"simulated audit persistence failure",
						)
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	input := DeleteInput{
		ConfirmationName: item.Name,
	}

	t.Log("rolling back deletion when audit persistence fails")

	failAudit = true

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		id,
		input,
	)

	failAudit = false

	requireSecretError(t, err, ErrInternal)

	current := getTestSecret(t, f, scope, id)

	if current.DisabledAt == nil ||
		current.LatestVersion != 2 {
		t.Fatal("failed deletion modified secret metadata")
	}

	versions := getStoredVersions(t, f, id)

	if len(versions) != 2 {
		t.Fatal("failed deletion removed historical versions")
	}

	requireVersionValue(
		t,
		f,
		scope,
		versions[0],
		[]byte("first-test-value"),
	)

	requireVersionValue(
		t,
		f,
		scope,
		versions[1],
		[]byte("second-test-value"),
	)

	requireSecretAuditCount(t, f, id, 3)

	t.Log("retrying deletion after audit recovery")

	_, err = f.service.Delete(
		f.ctx,
		f.ownerID,
		scope,
		id,
		input,
	)
	requireSecretError(t, err, nil)

	_, err = f.service.Get(
		f.ctx,
		f.ownerID,
		scope,
		id,
	)
	requireSecretError(t, err, ErrNotFound)

	if len(getStoredVersions(t, f, id)) != 0 {
		t.Fatal("successful retry retained versions")
	}

	requireSecretAuditCount(t, f, id, 4)
}
