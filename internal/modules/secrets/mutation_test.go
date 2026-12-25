package secrets

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestSecretServiceLifecycle(t *testing.T) {
	f := newSecretFixture(t)

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.environment,
		"API_TOKEN",
		[]byte("original-test-value"),
	)

	id := secretTestID(t, item)

	t.Log("disabling a secret")

	requestID := uuid.New()

	disabled, err := f.service.Disable(
		logging.WithRequestID(f.ctx, requestID),
		f.adminID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	if !disabled.Changed ||
		disabled.Secret.DisabledAt == nil ||
		disabled.Secret.LatestVersion != 1 {
		t.Fatal("unexpected disabled secret state")
	}

	requireSecretAuditEvent(
		t,
		f,
		f.environment,
		id,
		f.adminID,
		requestID,
		audit.ActionSecretDisabled,
	)

	before := getTestSecret(
		t,
		f,
		f.environment,
		id,
	)

	t.Log("verifying idempotent disable")

	repeated, err := f.service.Disable(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	if repeated.Changed ||
		repeated.Secret.DisabledAt == nil ||
		!repeated.Secret.UpdatedAt.Equal(before.UpdatedAt) ||
		!repeated.Secret.DisabledAt.Equal(*before.DisabledAt) {
		t.Fatal("repeated disable changed secret")
	}

	requireSecretAuditCount(t, f, id, 2)

	t.Log("replacing the value while disabled")

	value := []byte("replacement-test-value")

	updated, err := f.service.UpdateValue(
		f.ctx,
		f.adminID,
		f.environment,
		id,
		UpdateValueInput{
			Value: value,
		},
	)

	requireSecretError(t, err, nil)

	if updated.Secret.DisabledAt == nil ||
		updated.Secret.LatestVersion != 2 {
		t.Fatal("value rotation changed lifecycle state")
	}

	versions := getStoredVersions(t, f, id)

	if len(versions) != 2 {
		t.Fatal("expected two versions")
	}

	requireVersionValue(
		t,
		f,
		f.environment,
		versions[1],
		value,
	)

	t.Log("enabling the secret")

	requestID = uuid.New()

	enabled, err := f.service.Enable(
		logging.WithRequestID(f.ctx, requestID),
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	if !enabled.Changed ||
		enabled.Secret.DisabledAt != nil ||
		enabled.Secret.LatestVersion != 2 {
		t.Fatal("unexpected enabled secret state")
	}

	requireSecretAuditEvent(
		t,
		f,
		f.environment,
		id,
		f.ownerID,
		requestID,
		audit.ActionSecretEnabled,
	)

	before = getTestSecret(
		t,
		f,
		f.environment,
		id,
	)

	repeated, err = f.service.Enable(
		f.ctx,
		f.adminID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	if repeated.Changed ||
		repeated.Secret.DisabledAt != nil ||
		!repeated.Secret.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("repeated enable changed secret")
	}

	requireSecretAuditCount(t, f, id, 4)

	t.Log("preventing implicit deletion through environment")

	err = f.client.Environment.
		DeleteOneID(f.environment.EnvironmentID).
		Exec(f.ctx)

	if !database.IsConstraintError(err) {
		t.Fatal("environment with secrets must not be deleted")
	}
}

func TestSecretServiceArchivedScopes(t *testing.T) {
	f := newSecretFixture(t)

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.environment,
		"API_TOKEN",
		[]byte("test-value"),
	)

	id := secretTestID(t, item)

	t.Log("rejecting mutations in archived environment")

	_, err := f.client.Environment.
		UpdateOneID(f.environment.EnvironmentID).
		SetArchivedAt(time.Now().UTC()).
		Save(f.ctx)

	requireSecretError(t, err, nil)

	requireArchivedSecretOperations(t, f, id)

	_, err = f.client.Environment.
		UpdateOneID(f.environment.EnvironmentID).
		ClearArchivedAt().
		Save(f.ctx)

	requireSecretError(t, err, nil)

	t.Log("rejecting mutations in archived project")

	_, err = f.client.Project.
		UpdateOneID(f.environment.ProjectID).
		SetArchivedAt(time.Now().UTC()).
		Save(f.ctx)

	requireSecretError(t, err, nil)

	requireArchivedSecretOperations(t, f, id)

	requireSecretAuditCount(t, f, id, 1)
}

func requireArchivedSecretOperations(
	t *testing.T,
	f secretFixture,
	id uuid.UUID,
) {
	t.Helper()

	_, err := f.service.Get(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	_, err = f.service.List(
		f.ctx,
		f.ownerID,
		f.environment,
	)

	requireSecretError(t, err, nil)

	_, err = f.service.Create(
		f.ctx,
		f.ownerID,
		f.environment,
		CreateInput{
			Name:  "BLOCKED_SECRET",
			Value: []byte("test-value"),
		},
	)

	requireSecretError(t, err, ErrConflict)

	_, err = f.service.UpdateValue(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
		UpdateValueInput{
			Value: []byte("test-value"),
		},
	)

	requireSecretError(t, err, ErrConflict)

	_, err = f.service.Disable(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, ErrConflict)

	_, err = f.service.Enable(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, ErrConflict)
}

type failingSecretKeyProvider struct {
	encryption.KeyProvider
}

func (p failingSecretKeyProvider) Wrap(
	_ context.Context,
	_ []byte,
	_ []byte,
) (encryption.WrappedKey, error) {
	return encryption.WrappedKey{},
		errors.New("private injected provider failure")
}

func TestSecretServiceTransactionRollback(t *testing.T) {
	f := newSecretFixture(t)

	var failAction audit.Action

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
						failAction != "" {
						action, exists := event.Action()

						if exists &&
							action == string(failAction) {
							return nil, errors.New(
								"private injected audit failure",
							)
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	t.Log("rolling back creation when audit persistence fails")

	failAction = audit.ActionSecretCreated

	_, err := f.service.Create(
		f.ctx,
		f.ownerID,
		f.workspace,
		CreateInput{
			Name:  "ROLLBACK_SECRET",
			Value: []byte("test-value"),
		},
	)

	requireSecretError(t, err, ErrInternal)

	failAction = ""

	requireSecretWorkspaceCounts(t, f, 0, 0, 0)

	t.Log("rolling back creation when encryption fails")

	failedEncryption, err := encryption.NewService(
		failingSecretKeyProvider{
			KeyProvider: f.provider,
		},
	)

	requireSecretError(t, err, nil)

	failedService := NewService(
		f.client,
		failedEncryption,
	)

	_, err = failedService.Create(
		f.ctx,
		f.ownerID,
		f.workspace,
		CreateInput{
			Name:  "FAILED_ENCRYPTION",
			Value: []byte("test-value"),
		},
	)

	requireSecretError(
		t,
		err,
		ErrEncryptionUnavailable,
	)

	requireSecretWorkspaceCounts(t, f, 0, 0, 0)

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.workspace,
		"ROLLBACK_SECRET",
		[]byte("original-value"),
	)

	id := secretTestID(t, item)

	before := getTestSecret(
		t,
		f,
		f.workspace,
		id,
	)

	t.Log("rolling back value update when audit fails")

	failAction = audit.ActionSecretValueUpdated

	_, err = f.service.UpdateValue(
		f.ctx,
		f.ownerID,
		f.workspace,
		id,
		UpdateValueInput{
			Value: []byte("replacement-value"),
		},
	)

	requireSecretError(t, err, ErrInternal)

	failAction = ""

	requireSecretWorkspaceCounts(t, f, 1, 1, 1)

	t.Log("rolling back value update when provider fails")

	_, err = failedService.UpdateValue(
		f.ctx,
		f.ownerID,
		f.workspace,
		id,
		UpdateValueInput{
			Value: []byte("replacement-value"),
		},
	)

	requireSecretError(
		t,
		err,
		ErrEncryptionUnavailable,
	)

	requireSecretWorkspaceCounts(t, f, 1, 1, 1)

	t.Log("rolling back disable when audit fails")

	failAction = audit.ActionSecretDisabled

	_, err = f.service.Disable(
		f.ctx,
		f.ownerID,
		f.workspace,
		id,
	)

	requireSecretError(t, err, ErrInternal)

	failAction = ""

	after := getTestSecret(
		t,
		f,
		f.workspace,
		id,
	)

	if after.DisabledAt != nil ||
		after.LatestVersion != before.LatestVersion ||
		!after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("failed transaction changed secret")
	}

	requireSecretWorkspaceCounts(t, f, 1, 1, 1)

	versions := getStoredVersions(t, f, id)

	if len(versions) != 1 {
		t.Fatal("failed update created historical version")
	}

	requireVersionValue(
		t,
		f,
		f.workspace,
		versions[0],
		[]byte("original-value"),
	)

	disabled, err := f.service.Disable(
		f.ctx,
		f.ownerID,
		f.workspace,
		id,
	)

	requireSecretError(t, err, nil)

	if !disabled.Changed {
		t.Fatal("failed disable transaction prevented retry")
	}

	t.Log("rolling back enable when audit fails")

	failAction = audit.ActionSecretEnabled

	_, err = f.service.Enable(
		f.ctx,
		f.ownerID,
		f.workspace,
		id,
	)

	requireSecretError(t, err, ErrInternal)

	failAction = ""

	after = getTestSecret(
		t,
		f,
		f.workspace,
		id,
	)

	if after.DisabledAt == nil {
		t.Fatal("failed enable transaction enabled secret")
	}

	requireSecretWorkspaceCounts(t, f, 1, 1, 2)
}

func requireSecretWorkspaceCounts(
	t *testing.T,
	f secretFixture,
	expectedSecrets int,
	expectedVersions int,
	expectedAudits int,
) {
	t.Helper()

	workspaceID := f.workspace.WorkspaceID

	secretCount, err := f.client.Secret.
		Query().
		Where(
			secret.WorkspaceIDEQ(workspaceID),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	versionCount, err := f.client.SecretVersion.
		Query().
		Where(
			secretversion.HasSecretWith(
				secret.WorkspaceIDEQ(workspaceID),
			),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	auditCount, err := f.client.AuditEvent.
		Query().
		Where(
			auditevent.WorkspaceIDEQ(workspaceID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceSecret),
			),
		).
		Count(f.ctx)

	requireSecretError(t, err, nil)

	if secretCount != expectedSecrets ||
		versionCount != expectedVersions ||
		auditCount != expectedAudits {
		t.Fatalf(
			"unexpected counts: secrets=%d versions=%d audits=%d",
			secretCount,
			versionCount,
			auditCount,
		)
	}
}

func TestSecretServiceConcurrentVersions(t *testing.T) {
	f := newSecretFixture(t)

	item := createTestSecret(
		t,
		f,
		f.ownerID,
		f.workspace,
		"CONCURRENT_SECRET",
		[]byte("initial-value"),
	)

	id := secretTestID(t, item)

	const writers = 8

	type writeResult struct {
		version int64
		value   string
		err     error
	}

	start := make(chan struct{})
	results := make(chan writeResult, writers)

	for i := 0; i < writers; i++ {
		go func(index int) {
			<-start

			actorID := f.ownerID

			if index%2 == 0 {
				actorID = f.adminID
			}

			value := fmt.Sprintf(
				"concurrent-test-value-%d",
				index,
			)

			result, err := f.service.UpdateValue(
				f.ctx,
				actorID,
				f.workspace,
				id,
				UpdateValueInput{
					Value: []byte(value),
				},
			)

			results <- writeResult{
				version: result.Secret.LatestVersion,
				value:   value,
				err:     err,
			}
		}(i)
	}

	t.Log("starting concurrent secret value updates")

	close(start)

	expected := map[int64]string{
		1: "initial-value",
	}

	for i := 0; i < writers; i++ {
		result := <-results

		if result.err != nil {
			t.Errorf(
				"concurrent secret update failed: %v",
				result.err,
			)
			continue
		}

		if _, exists := expected[result.version]; exists {
			t.Errorf(
				"duplicate version number: %d",
				result.version,
			)
			continue
		}

		expected[result.version] = result.value
	}

	if t.Failed() {
		return
	}

	t.Log("verifying contiguous and decryptable versions")

	versions := getStoredVersions(t, f, id)

	if len(versions) != writers+1 {
		t.Fatal("incorrect number of stored versions")
	}

	for i, version := range versions {
		expectedNumber := int64(i + 1)

		if version.Version != expectedNumber {
			t.Fatal("non-contiguous secret versions")
		}

		value, exists := expected[expectedNumber]

		if !exists {
			t.Fatal("missing expected secret version")
		}

		requireVersionValue(
			t,
			f,
			f.workspace,
			version,
			[]byte(value),
		)
	}

	current := getTestSecret(
		t,
		f,
		f.workspace,
		id,
	)

	if current.LatestVersion != int64(writers+1) {
		t.Fatal("incorrect current secret version")
	}

	requireSecretAuditCount(
		t,
		f,
		id,
		writers+1,
	)

	requireSecretWorkspaceCounts(
		t,
		f,
		1,
		writers+1,
		writers+1,
	)
}
