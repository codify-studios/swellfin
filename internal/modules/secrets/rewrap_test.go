package secrets

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestSecretKeyRewrap(t *testing.T) {
	f := newSecretFixture(t)

	keyID := "rotation-" + uuid.New().String()

	firstKey := newRotationTestKey(t, 1)
	secondKey := newRotationTestKey(t, 2)

	oldProvider := newRotationTestProvider(
		t,
		keyID,
		1,
		firstKey,
		secondKey,
	)

	newProvider := newRotationTestProvider(
		t,
		keyID,
		2,
		firstKey,
		secondKey,
	)

	oldEncryption, err := encryption.NewService(
		oldProvider,
	)

	requireSecretError(t, err, nil)

	newEncryption, err := encryption.NewService(
		newProvider,
	)

	requireSecretError(t, err, nil)

	f.service = NewService(
		f.client,
		oldEncryption,
	)

	firstValue := []byte("first-rotation-test-value")
	secondValue := []byte("second-rotation-test-value")

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.environment,
		"ROTATION_SECRET",
		firstValue,
	)

	id := secretTestID(t, item)

	_, err = f.service.UpdateValue(
		f.ctx,
		f.adminID,
		f.environment,
		id,
		UpdateValueInput{
			Value: secondValue,
		},
	)

	requireSecretError(t, err, nil)

	_, err = f.service.Disable(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	before := getTestSecret(
		t,
		f,
		f.environment,
		id,
	)

	originalVersions := getStoredVersions(t, f, id)

	if len(originalVersions) != 2 {
		t.Fatal("expected two initial versions")
	}

	t.Log("archiving project and environment before rewrap")

	_, err = f.client.Environment.
		UpdateOneID(f.environment.EnvironmentID).
		SetArchivedAt(time.Now().UTC()).
		Save(f.ctx)

	requireSecretError(t, err, nil)

	_, err = f.client.Project.
		UpdateOneID(f.environment.ProjectID).
		SetArchivedAt(time.Now().UTC()).
		Save(f.ctx)

	requireSecretError(t, err, nil)

	maintenance := NewMaintenanceService(
		f.client,
		newEncryption,
	)

	t.Log("rejecting foreign workspace version references")

	_, err = maintenance.RewrapVersion(
		f.ctx,
		f.foreign.WorkspaceID,
		originalVersions[0].ID,
	)

	requireSecretError(t, err, ErrNotFound)

	t.Log("rewrapping historical secret versions")

	for _, original := range originalVersions {
		requestID := uuid.New()

		result, err := maintenance.RewrapVersion(
			logging.WithRequestID(f.ctx, requestID),
			f.environment.WorkspaceID,
			original.ID,
		)

		requireSecretError(t, err, nil)

		if !result.Changed ||
			result.SecretID != id ||
			result.VersionID != original.ID ||
			result.PreviousKeyVersion != 1 ||
			result.KeyVersion != 2 {
			t.Fatal("unexpected key rewrap result")
		}

		requireRewrapAudit(
			t,
			f,
			f.environment.WorkspaceID,
			original.ID,
			requestID,
		)

		updated, err := f.client.SecretVersion.Get(
			f.ctx,
			original.ID,
		)

		requireSecretError(t, err, nil)

		requireUnchangedValueCiphertext(
			t,
			original,
			updated,
		)

		if updated.KeyVersion != 2 ||
			updated.RewrappedAt == nil ||
			bytes.Equal(
				original.WrappedKey,
				updated.WrappedKey,
			) {
			t.Fatal("wrapped key was not rotated")
		}
	}

	t.Log("verifying decryptability without the old key")

	newOnlyProvider := newRotationTestProvider(
		t,
		keyID,
		2,
		secondKey,
	)

	newOnlyEncryption, err := encryption.NewService(
		newOnlyProvider,
	)

	requireSecretError(t, err, nil)

	f.crypto = newOnlyEncryption

	updatedVersions := getStoredVersions(t, f, id)

	if len(updatedVersions) != 2 {
		t.Fatal("rewrap created additional value versions")
	}

	requireVersionValue(
		t,
		f,
		f.environment,
		updatedVersions[0],
		firstValue,
	)

	requireVersionValue(
		t,
		f,
		f.environment,
		updatedVersions[1],
		secondValue,
	)

	after := getTestSecret(
		t,
		f,
		f.environment,
		id,
	)

	if after.LatestVersion != before.LatestVersion ||
		after.DisabledAt == nil ||
		!after.UpdatedAt.Equal(before.UpdatedAt) ||
		!after.DisabledAt.Equal(*before.DisabledAt) {
		t.Fatal("rewrap modified logical secret state")
	}

	t.Log("verifying idempotent rewrap")

	result, err := maintenance.RewrapVersion(
		f.ctx,
		f.environment.WorkspaceID,
		updatedVersions[0].ID,
	)

	requireSecretError(t, err, nil)

	if result.Changed ||
		result.PreviousKeyVersion != 2 ||
		result.KeyVersion != 2 {
		t.Fatal("current wrapping key was unnecessarily changed")
	}

	t.Log("rejecting key version downgrade")

	staleMaintenance := NewMaintenanceService(
		f.client,
		oldEncryption,
	)

	_, err = staleMaintenance.RewrapVersion(
		f.ctx,
		f.environment.WorkspaceID,
		updatedVersions[0].ID,
	)

	requireSecretError(t, err, ErrConflict)

	finalVersions := getStoredVersions(t, f, id)

	for i, version := range finalVersions {
		expected := updatedVersions[i]

		if version.KeyVersion != 2 ||
			!bytes.Equal(
				version.WrappedKey,
				expected.WrappedKey,
			) ||
			version.RewrappedAt == nil ||
			!version.RewrappedAt.Equal(*expected.RewrappedAt) {
			t.Fatal("idempotent or rejected rewrap changed version")
		}

		requireRewrapAuditCount(
			t,
			f,
			version.ID,
			1,
		)
	}

	requireSecretAuditCount(t, f, id, 3)
}

func TestSecretKeyRewrapProviderMigration(t *testing.T) {
	f := newSecretFixture(t)

	value := []byte("provider-migration-test-value")

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.workspace,
		"MIGRATION_SECRET",
		value,
	)

	id := secretTestID(t, item)

	versions := getStoredVersions(t, f, id)

	if len(versions) != 1 {
		t.Fatal("expected one initial version")
	}

	original := versions[0]

	destinationProvider, destinationOnly := newSecretTestEncryption(t)

	t.Log("rejecting migration without historical provider")

	unavailableMaintenance := NewMaintenanceService(
		f.client,
		destinationOnly,
	)

	_, err := unavailableMaintenance.RewrapVersion(
		f.ctx,
		f.workspace.WorkspaceID,
		original.ID,
	)

	requireSecretError(
		t,
		err,
		ErrEncryptionUnavailable,
	)

	requireRewrapAuditCount(
		t,
		f,
		original.ID,
		0,
	)

	migrationEncryption, err := encryption.NewService(
		destinationProvider,
		f.provider,
	)

	requireSecretError(t, err, nil)

	maintenance := NewMaintenanceService(
		f.client,
		migrationEncryption,
	)

	failAudit := true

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
						failAudit {
						action, exists := event.Action()

						if exists &&
							action == string(audit.ActionSecretKeyRewrapped) {
							return nil, errors.New(
								"injected rewrap audit failure",
							)
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("rolling back provider migration when audit fails")

	_, err = maintenance.RewrapVersion(
		f.ctx,
		f.workspace.WorkspaceID,
		original.ID,
	)

	requireSecretError(t, err, ErrInternal)

	afterFailure, err := f.client.SecretVersion.Get(
		f.ctx,
		original.ID,
	)

	requireSecretError(t, err, nil)

	requireUnchangedValueCiphertext(
		t,
		original,
		afterFailure,
	)

	if afterFailure.KeyID != original.KeyID ||
		afterFailure.KeyVersion != original.KeyVersion ||
		afterFailure.RewrappedAt != nil ||
		!bytes.Equal(
			afterFailure.WrappedKey,
			original.WrappedKey,
		) {
		t.Fatal("failed migration changed stored wrapped key")
	}

	requireRewrapAuditCount(
		t,
		f,
		original.ID,
		0,
	)

	t.Log("committing provider migration")

	failAudit = false

	requestID := uuid.New()

	result, err := maintenance.RewrapVersion(
		logging.WithRequestID(f.ctx, requestID),
		f.workspace.WorkspaceID,
		original.ID,
	)

	requireSecretError(t, err, nil)

	if !result.Changed {
		t.Fatal("provider migration was not persisted")
	}

	migrated, err := f.client.SecretVersion.Get(
		f.ctx,
		original.ID,
	)

	requireSecretError(t, err, nil)

	requireUnchangedValueCiphertext(
		t,
		original,
		migrated,
	)

	if migrated.KeyID != destinationProvider.Ref().KeyID ||
		migrated.KeyProvider != destinationProvider.Ref().Provider ||
		migrated.RewrappedAt == nil ||
		migrated.KeyVersion != 1 {
		t.Fatal("unexpected migrated key metadata")
	}

	f.crypto = destinationOnly

	requireVersionValue(
		t,
		f,
		f.workspace,
		migrated,
		value,
	)

	requireRewrapAudit(
		t,
		f,
		f.workspace.WorkspaceID,
		migrated.ID,
		requestID,
	)

	requireRewrapAuditCount(
		t,
		f,
		migrated.ID,
		1,
	)

	requireSecretAuditCount(t, f, id, 1)
}

func newRotationTestKey(
	t *testing.T,
	version uint32,
) encryption.KeyringEntry {
	t.Helper()

	key := make([]byte, encryption.KeyBytes)
	defer clear(key)

	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}

	return encryption.KeyringEntry{
		Version: version,
		Key:     base64.StdEncoding.EncodeToString(key),
	}
}

func newRotationTestProvider(
	t *testing.T,
	keyID string,
	activeVersion uint32,
	keys ...encryption.KeyringEntry,
) *encryption.LocalProvider {
	t.Helper()

	data, err := json.Marshal(encryption.Keyring{
		FormatVersion: 1,
		KeyID:         keyID,
		ActiveVersion: activeVersion,
		Keys:          keys,
	})

	requireSecretError(t, err, nil)

	defer clear(data)

	provider, err := encryption.ParseLocalProvider(data)

	requireSecretError(t, err, nil)

	return provider
}

func requireUnchangedValueCiphertext(
	t *testing.T,
	before *ent.SecretVersion,
	after *ent.SecretVersion,
) {
	t.Helper()

	if before.ID != after.ID ||
		before.SecretID != after.SecretID ||
		before.Version != after.Version ||
		before.Algorithm != after.Algorithm ||
		before.FormatVersion != after.FormatVersion ||
		!before.CreatedAt.Equal(after.CreatedAt) ||
		!bytes.Equal(before.Ciphertext, after.Ciphertext) {
		t.Fatal("key rewrap modified immutable secret data")
	}
}

func requireRewrapAudit(
	t *testing.T,
	f secretFixture,
	workspaceID uuid.UUID,
	versionID uuid.UUID,
	requestID uuid.UUID,
) {
	t.Helper()

	count, err := f.client.AuditEvent.
		Query().
		Where(
			auditevent.WorkspaceIDEQ(workspaceID),
			auditevent.ResourceIDEQ(versionID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceSecretVersion),
			),
			auditevent.ActorTypeEQ(auditevent.ActorTypeSystem),
			auditevent.ActorIDIsNil(),
			auditevent.RequestIDEQ(requestID),
			auditevent.ActionEQ(
				string(audit.ActionSecretKeyRewrapped),
			),
			auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	if count != 1 {
		t.Fatal("missing correlated system rewrap audit event")
	}
}

func requireRewrapAuditCount(
	t *testing.T,
	f secretFixture,
	versionID uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := f.client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(versionID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceSecretVersion),
			),
			auditevent.ActionEQ(
				string(audit.ActionSecretKeyRewrapped),
			),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	if count != expected {
		t.Fatalf(
			"expected %d key rewrap audit events, got %d",
			expected,
			count,
		)
	}
}
