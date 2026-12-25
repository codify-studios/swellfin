package secrets

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestSecretServiceStorage(t *testing.T) {
	f := newSecretFixture(t)

	value := []byte(
		"fixture-secret-value-" + uuid.New().String(),
	)
	defer clear(value)

	requestID := uuid.New()

	t.Log("creating encrypted environment secret")

	item, err := f.service.Create(
		logging.WithRequestID(f.ctx, requestID),
		f.ownerID,
		f.environment,
		CreateInput{
			Name:  "DATABASE_PASSWORD",
			Value: value,
		},
	)

	requireSecretError(t, err, nil)

	id := secretTestID(t, item)

	if item.Name != "DATABASE_PASSWORD" ||
		item.LatestVersion != 1 ||
		item.Scope != ScopeEnvironment ||
		item.DisabledAt != nil ||
		item.WorkspaceID != f.environment.WorkspaceID.String() ||
		item.ProjectID == nil ||
		*item.ProjectID != f.environment.ProjectID.String() ||
		item.EnvironmentID == nil ||
		*item.EnvironmentID != f.environment.EnvironmentID.String() {
		t.Fatal("unexpected secret metadata")
	}

	requireSecretAuditEvent(
		t,
		f,
		f.environment,
		id,
		f.ownerID,
		requestID,
		audit.ActionSecretCreated,
	)

	t.Log("verifying persisted ciphertext and wrapped key")

	stored := getStoredVersions(t, f, id)

	if len(stored) != 1 {
		t.Fatal("expected exactly one initial version")
	}

	first := stored[0]

	if first.Version != 1 ||
		first.FormatVersion != encryption.FormatVersion ||
		first.Algorithm != encryption.Algorithm ||
		first.KeyProvider != encryption.ProviderLocal ||
		first.KeyID != f.provider.Ref().KeyID ||
		first.KeyVersion != 1 {
		t.Fatal("unexpected stored encryption metadata")
	}

	if bytes.Contains(first.Ciphertext, value) ||
		bytes.Contains(first.WrappedKey, value) {
		t.Fatal("plaintext found in encrypted storage fields")
	}

	requireVersionValue(
		t,
		f,
		f.environment,
		first,
		value,
	)

	foreignBinding := encryption.Binding{
		WorkspaceID:   f.foreign.WorkspaceID,
		EnvironmentID: f.foreign.EnvironmentID,
		SecretID:      id,
		VersionID:     first.ID,
	}

	opened, err := f.crypto.Open(
		f.ctx,
		foreignBinding,
		storedEnvelope(first),
	)

	if err == nil || opened != nil {
		clear(opened)
		t.Fatal("foreign scope decrypted secret")
	}

	t.Log("creating another version with the same value")

	updateRequestID := uuid.New()

	updated, err := f.service.UpdateValue(
		logging.WithRequestID(f.ctx, updateRequestID),
		f.adminID,
		f.environment,
		id,
		UpdateValueInput{
			Value: value,
		},
	)

	requireSecretError(t, err, nil)

	if !updated.Changed ||
		updated.Secret.LatestVersion != 2 {
		t.Fatal("expected second secret version")
	}

	requireSecretAuditEvent(
		t,
		f,
		f.environment,
		id,
		f.adminID,
		updateRequestID,
		audit.ActionSecretValueUpdated,
	)

	stored = getStoredVersions(t, f, id)

	if len(stored) != 2 {
		t.Fatal("expected two secret versions")
	}

	if bytes.Equal(
		stored[0].Ciphertext,
		stored[1].Ciphertext,
	) || bytes.Equal(
		stored[0].WrappedKey,
		stored[1].WrappedKey,
	) {
		t.Fatal("secret version encryption was reused")
	}

	for _, version := range stored {
		requireVersionValue(
			t,
			f,
			f.environment,
			version,
			value,
		)
	}

	t.Log("verifying empty and binary secret values")

	binaryValue := []byte{
		0x00,
		0xff,
		0x01,
		0x0a,
		0x00,
	}

	updated, err = f.service.UpdateValue(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
		UpdateValueInput{
			Value: binaryValue,
		},
	)

	requireSecretError(t, err, nil)

	if updated.Secret.LatestVersion != 3 {
		t.Fatal("expected third version")
	}

	updated, err = f.service.UpdateValue(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
		UpdateValueInput{
			Value: []byte{},
		},
	)

	requireSecretError(t, err, nil)

	if updated.Secret.LatestVersion != 4 {
		t.Fatal("expected fourth version")
	}

	stored = getStoredVersions(t, f, id)

	if len(stored) != 4 {
		t.Fatal("expected four stored versions")
	}

	requireVersionValue(
		t,
		f,
		f.environment,
		stored[2],
		binaryValue,
	)

	requireVersionValue(
		t,
		f,
		f.environment,
		stored[3],
		[]byte{},
	)

	t.Log("verifying metadata-only read responses")

	current := getTestSecret(
		t,
		f,
		f.environment,
		id,
	)

	if current.LatestVersion != 4 {
		t.Fatal("incorrect latest version")
	}

	items, err := f.service.List(
		f.ctx,
		f.ownerID,
		f.environment,
	)

	requireSecretError(t, err, nil)

	if len(items) != 1 ||
		items[0].ID != item.ID ||
		items[0].LatestVersion != 4 {
		t.Fatal("incorrect secret list")
	}

	versions, err := f.service.ListVersions(
		f.ctx,
		f.ownerID,
		f.environment,
		id,
	)

	requireSecretError(t, err, nil)

	if len(versions) != 4 {
		t.Fatal("incorrect version history length")
	}

	for i, version := range versions {
		if version.Version != int64(4-i) {
			t.Fatal("version history is not newest first")
		}

		requireJSONFields(
			t,
			version,
			"id",
			"version",
			"createdAt",
		)
	}

	requireJSONFields(
		t,
		current,
		"id",
		"workspaceId",
		"projectId",
		"environmentId",
		"scope",
		"name",
		"latestVersion",
		"createdAt",
		"updatedAt",
		"disabledAt",
	)

	requireSecretAuditCount(t, f, id, 4)
}

func TestSecretServiceAuthorization(t *testing.T) {
	f := newSecretFixture(t)

	value := []byte("integration-test-value")

	t.Log("creating identical secret names in separate scopes")

	workspaceSecret := createTestSecret(
		t,
		f,
		f.ownerID,
		f.workspace,
		"API_TOKEN",
		value,
	)

	environmentSecret := createTestSecret(
		t,
		f,
		f.adminID,
		f.environment,
		"API_TOKEN",
		value,
	)

	siblingSecret := createTestSecret(
		t,
		f,
		f.ownerID,
		f.sibling,
		"API_TOKEN",
		value,
	)

	otherProjectSecret := createTestSecret(
		t,
		f,
		f.ownerID,
		f.otherProject,
		"API_TOKEN",
		value,
	)

	foreignSecret := createTestSecret(
		t,
		f,
		f.outsiderID,
		f.foreign,
		"API_TOKEN",
		value,
	)

	environmentID := secretTestID(
		t,
		environmentSecret,
	)

	foreignID := secretTestID(
		t,
		foreignSecret,
	)

	for _, scope := range []Scope{
		f.workspace,
		f.environment,
	} {
		_, err := f.service.Create(
			f.ctx,
			f.ownerID,
			scope,
			CreateInput{
				Name:  "API_TOKEN",
				Value: value,
			},
		)

		requireSecretError(t, err, ErrConflict)
	}

	t.Log("verifying strict scope isolation")

	tests := []struct {
		scope Scope
		item  Summary
	}{
		{f.workspace, workspaceSecret},
		{f.environment, environmentSecret},
		{f.sibling, siblingSecret},
		{f.otherProject, otherProjectSecret},
		{f.foreign, foreignSecret},
	}

	for _, tt := range tests {
		items, err := f.service.List(
			f.ctx,
			f.ownerID,
			tt.scope,
		)

		requireSecretError(t, err, nil)

		if len(items) != 1 ||
			items[0].ID != tt.item.ID {
			t.Fatal("secret list crossed scope boundary")
		}
	}

	for _, scope := range []Scope{
		f.workspace,
		f.sibling,
		f.otherProject,
		f.foreign,
	} {
		_, err := f.service.Get(
			f.ctx,
			f.ownerID,
			scope,
			environmentID,
		)

		requireSecretError(t, err, ErrNotFound)
	}

	_, err := f.service.Get(
		f.ctx,
		f.ownerID,
		f.environment,
		foreignID,
	)

	requireSecretError(t, err, ErrNotFound)

	invalidScope := f.environment
	invalidScope.ProjectID = f.otherProject.ProjectID

	_, err = f.service.List(
		f.ctx,
		f.ownerID,
		invalidScope,
	)

	requireSecretError(t, err, ErrNotFound)

	invalidScope = f.foreign
	invalidScope.WorkspaceID = f.workspace.WorkspaceID

	_, err = f.service.List(
		f.ctx,
		f.ownerID,
		invalidScope,
	)

	requireSecretError(t, err, ErrNotFound)

	t.Log("verifying role-based authorization")

	denied := []struct {
		name string
		id   uuid.UUID
	}{
		{"member", f.memberID},
		{"viewer", f.viewerID},
		{"outsider", f.outsiderID},
	}

	for _, actor := range denied {
		t.Run(actor.name, func(t *testing.T) {
			requireDeniedSecretOperations(
				t,
				f,
				actor.id,
				environmentID,
			)
		})
	}

	_, err = f.service.Get(
		f.ctx,
		f.adminID,
		f.environment,
		environmentID,
	)

	requireSecretError(t, err, nil)

	t.Log("verifying membership revocation")

	_, err = f.client.WorkspaceMembership.
		Delete().
		Where(
			workspacemembership.UserIDEQ(f.adminID),
			workspacemembership.WorkspaceIDEQ(
				f.workspace.WorkspaceID,
			),
		).
		Exec(f.ctx)

	requireSecretError(t, err, nil)

	requireDeniedSecretOperations(
		t,
		f,
		f.adminID,
		environmentID,
	)

	requireSecretAuditCount(
		t,
		f,
		environmentID,
		1,
	)

	current := getTestSecret(
		t,
		f,
		f.environment,
		environmentID,
	)

	if current.LatestVersion != 1 ||
		current.DisabledAt != nil {
		t.Fatal("unauthorized mutation changed secret")
	}
}

func requireDeniedSecretOperations(
	t *testing.T,
	f secretFixture,
	actorID uuid.UUID,
	secretID uuid.UUID,
) {
	t.Helper()

	expected := workspaces.ErrAccessDenied

	_, err := f.service.List(
		f.ctx,
		actorID,
		f.environment,
	)

	requireSecretError(t, err, expected)

	_, err = f.service.Get(
		f.ctx,
		actorID,
		f.environment,
		secretID,
	)

	requireSecretError(t, err, expected)

	_, err = f.service.ListVersions(
		f.ctx,
		actorID,
		f.environment,
		secretID,
	)

	requireSecretError(t, err, expected)

	_, err = f.service.Create(
		f.ctx,
		actorID,
		f.environment,
		CreateInput{
			Name:  "UNAUTHORIZED_SECRET",
			Value: []byte("unauthorized-test-value"),
		},
	)

	requireSecretError(t, err, expected)

	_, err = f.service.UpdateValue(
		f.ctx,
		actorID,
		f.environment,
		secretID,
		UpdateValueInput{
			Value: []byte("unauthorized-test-value"),
		},
	)

	requireSecretError(t, err, expected)

	_, err = f.service.Disable(
		f.ctx,
		actorID,
		f.environment,
		secretID,
	)

	requireSecretError(t, err, expected)

	_, err = f.service.Enable(
		f.ctx,
		actorID,
		f.environment,
		secretID,
	)

	requireSecretError(t, err, expected)
}

func requireJSONFields(
	t *testing.T,
	value any,
	expected ...string,
) {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(
		data,
		&object,
	); err != nil {
		t.Fatal(err)
	}

	if len(object) != len(expected) {
		t.Fatal("unexpected fields in public response")
	}

	for _, field := range expected {
		if _, exists := object[field]; !exists {
			t.Fatalf(
				"missing public response field: %s",
				field,
			)
		}
	}
}
