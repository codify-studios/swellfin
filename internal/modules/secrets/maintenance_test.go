package secrets

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestSecretMaintenanceBatch(t *testing.T) {
	f := newSecretFixture(t)

	value := []byte("batch-test-value")

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.workspace,
		"BATCH_SECRET",
		value,
	)

	id := secretTestID(t, item)

	for i := 0; i < 2; i++ {
		_, err := f.service.UpdateValue(
			f.ctx,
			f.adminID,
			f.workspace,
			id,
			UpdateValueInput{
				Value: value,
			},
		)

		requireSecretError(t, err, nil)
	}

	foreign := createTestSecret(
		t,
		f,
		f.outsiderID,
		f.foreign,
		"BATCH_SECRET",
		value,
	)

	foreignID := secretTestID(t, foreign)

	destination, destinationOnly := newSecretTestEncryption(t)

	migration, err := encryption.NewService(
		destination,
		f.provider,
	)

	requireSecretError(t, err, nil)

	maintenance := NewMaintenanceService(
		f.client,
		migration,
	)

	selection := KeySelection{
		WorkspaceID: f.workspace.WorkspaceID,
		Provider:    f.provider.Ref().Provider,
		KeyID:       f.provider.Ref().KeyID,
		KeyVersion:  1,
	}

	t.Log("counting selected workspace key references")

	count, err := maintenance.CountKeyReferences(
		f.ctx,
		selection,
	)

	requireSecretError(t, err, nil)

	if count != 3 {
		t.Fatal("incorrect selected reference count")
	}

	usage, err := maintenance.KeyUsage(
		f.ctx,
		f.workspace.WorkspaceID,
	)

	requireSecretError(t, err, nil)

	if len(usage) != 1 ||
		usage[0].KeyID != selection.KeyID ||
		usage[0].KeyVersion != 1 ||
		usage[0].References != 3 {
		t.Fatal("incorrect key usage report")
	}

	t.Log("verifying stale batch selection is skipped")

	versions := getStoredVersions(t, f, id)

	staleSelection := selection
	staleSelection.KeyVersion = 2

	stale, err := maintenance.rewrapVersion(
		f.ctx,
		f.workspace.WorkspaceID,
		versions[0].ID,
		&staleSelection,
	)

	requireSecretError(t, err, nil)

	if stale.Changed {
		t.Fatal("stale selection changed secret version")
	}

	requireRewrapAuditCount(
		t,
		f,
		versions[0].ID,
		0,
	)

	t.Log("processing first bounded batch")

	first, err := maintenance.RewrapBatch(
		f.ctx,
		selection,
		2,
	)

	requireSecretError(t, err, nil)

	if first.Selected != 2 ||
		first.Changed != 2 ||
		first.Unchanged != 0 ||
		!first.RemainingKnown ||
		first.Remaining != 1 {
		t.Fatalf(
			"unexpected first batch result: %+v",
			first,
		)
	}

	t.Log("processing remaining versions")

	second, err := maintenance.RewrapBatch(
		f.ctx,
		selection,
		2,
	)

	requireSecretError(t, err, nil)

	if second.Selected != 1 ||
		second.Changed != 1 ||
		second.Unchanged != 0 ||
		!second.RemainingKnown ||
		second.Remaining != 0 {
		t.Fatalf(
			"unexpected second batch result: %+v",
			second,
		)
	}

	t.Log("verifying completed batch retry is harmless")

	retry, err := maintenance.RewrapBatch(
		f.ctx,
		selection,
		2,
	)

	requireSecretError(t, err, nil)

	if retry.Selected != 0 ||
		retry.Changed != 0 ||
		!retry.RemainingKnown ||
		retry.Remaining != 0 {
		t.Fatal("completed migration was not idempotent")
	}

	f.crypto = destinationOnly

	for _, version := range getStoredVersions(t, f, id) {
		requireVersionValue(
			t,
			f,
			f.workspace,
			version,
			value,
		)

		requireRewrapAuditCount(
			t,
			f,
			version.ID,
			1,
		)
	}

	t.Log("verifying untouched foreign workspace")

	foreignVersions := getStoredVersions(
		t,
		f,
		foreignID,
	)

	if len(foreignVersions) != 1 ||
		foreignVersions[0].KeyID != selection.KeyID ||
		foreignVersions[0].RewrappedAt != nil {
		t.Fatal("workspace batch modified foreign secret")
	}

	requireRewrapAuditCount(
		t,
		f,
		foreignVersions[0].ID,
		0,
	)

	usage, err = maintenance.KeyUsage(
		f.ctx,
		f.workspace.WorkspaceID,
	)

	requireSecretError(t, err, nil)

	if len(usage) != 1 ||
		usage[0].KeyID != destination.Ref().KeyID ||
		usage[0].References != 3 {
		t.Fatal("key usage did not reflect completed migration")
	}

	t.Log("rejecting invalid workspace and batch limit")

	invalidWorkspace := selection
	invalidWorkspace.WorkspaceID = uuid.New()

	_, err = maintenance.CountKeyReferences(
		f.ctx,
		invalidWorkspace,
	)

	requireSecretError(t, err, ErrNotFound)

	_, err = maintenance.RewrapBatch(
		f.ctx,
		selection,
		MaxRewrapBatchSize+1,
	)

	requireSecretError(t, err, ErrInvalidInput)
}

func TestSecretMaintenanceBatchRecovery(t *testing.T) {
	f := newSecretFixture(t)

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.workspace,
		"RECOVERY_SECRET",
		[]byte("test-value"),
	)

	id := secretTestID(t, item)

	for i := 0; i < 2; i++ {
		_, err := f.service.UpdateValue(
			f.ctx,
			f.ownerID,
			f.workspace,
			id,
			UpdateValueInput{
				Value: []byte("test-value"),
			},
		)

		requireSecretError(t, err, nil)
	}

	destination, _ := newSecretTestEncryption(t)

	migration, err := encryption.NewService(
		destination,
		f.provider,
	)

	requireSecretError(t, err, nil)

	maintenance := NewMaintenanceService(
		f.client,
		migration,
	)

	selection := KeySelection{
		WorkspaceID: f.workspace.WorkspaceID,
		Provider:    f.provider.Ref().Provider,
		KeyID:       f.provider.Ref().KeyID,
		KeyVersion:  1,
	}

	fail := true
	attempts := 0

	f.client.AuditEvent.Use(
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(
				func(
					ctx context.Context,
					mutation ent.Mutation,
				) (ent.Value, error) {
					event, ok := mutation.(*ent.AuditEventMutation)

					if ok &&
						event.Op() == ent.OpCreate &&
						fail {
						action, exists := event.Action()

						if exists &&
							action == string(audit.ActionSecretKeyRewrapped) {
							attempts++

							if attempts == 2 {
								return nil, errors.New(
									"injected batch failure",
								)
							}
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("interrupting batch after first committed version")

	partial, err := maintenance.RewrapBatch(
		f.ctx,
		selection,
		3,
	)

	requireSecretError(t, err, ErrInternal)

	if partial.Changed != 1 ||
		!partial.RemainingKnown ||
		partial.Remaining != 2 {
		t.Fatalf(
			"unexpected partial batch result: %+v",
			partial,
		)
	}

	t.Log("resuming interrupted migration")

	fail = false

	completed, err := maintenance.RewrapBatch(
		f.ctx,
		selection,
		3,
	)

	requireSecretError(t, err, nil)

	if completed.Changed != 2 ||
		!completed.RemainingKnown ||
		completed.Remaining != 0 {
		t.Fatalf(
			"unexpected resumed batch result: %+v",
			completed,
		)
	}

	for _, version := range getStoredVersions(t, f, id) {
		if version.KeyID != destination.Ref().KeyID {
			t.Fatal("historical version was not migrated")
		}

		requireRewrapAuditCount(
			t,
			f,
			version.ID,
			1,
		)
	}
}

func TestKeySelectionValidation(t *testing.T) {
	valid := KeySelection{
		Provider:   "local",
		KeyID:      "test-key",
		KeyVersion: 1,
	}

	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}

	tests := []KeySelection{
		{},
		{
			KeyID:      "test-key",
			KeyVersion: 1,
		},
		{
			Provider:   "local",
			KeyVersion: 1,
		},
		{
			Provider: "local",
			KeyID:    "test-key",
		},
	}

	for _, item := range tests {
		requireSecretError(
			t,
			item.Validate(),
			ErrInvalidInput,
		)
	}
}
