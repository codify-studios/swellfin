package rpc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/secrets"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secret"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

type secretRPCTestActor struct {
	id  uuid.UUID
	ctx context.Context
}

type secretRPCTestPublisher struct {
	calls       int
	workspaceID uuid.UUID
	onPublish   func(uuid.UUID)
	err         error
}

func (p *secretRPCTestPublisher) PublishSecretChanged(
	workspaceID uuid.UUID,
) error {
	p.calls++
	p.workspaceID = workspaceID

	if p.onPublish != nil {
		p.onPublish(workspaceID)
	}

	return p.err
}

func newRPCSecretEncryption(
	t *testing.T,
) *encryption.Service {
	t.Helper()

	key := make([]byte, encryption.KeyBytes)

	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	defer clear(key)

	data, err := json.Marshal(encryption.Keyring{
		FormatVersion: 1,
		KeyID:         "rpc-secret-integration",
		ActiveVersion: 1,
		Keys: []encryption.KeyringEntry{
			{
				Version: 1,
				Key:     base64.StdEncoding.EncodeToString(key),
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)

	provider, err := encryption.ParseLocalProvider(data)
	if err != nil {
		t.Fatal(err)
	}

	service, err := encryption.NewService(provider)
	if err != nil {
		t.Fatal(err)
	}

	return service
}

func registerRPCSecretCleanup(
	t *testing.T,
	client *ent.Client,
	workspaceIDs ...uuid.UUID,
) {
	t.Helper()

	registerRPCEnvironmentCleanup(
		t,
		client,
		workspaceIDs...,
	)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := client.SecretVersion.Delete().
			Where(
				secretversion.HasSecretWith(
					secret.WorkspaceIDIn(workspaceIDs...),
				),
			).
			Exec(ctx); err != nil {
			t.Errorf("cleanup secret versions: %v", err)
		}

		if _, err := client.Secret.Delete().
			Where(secret.WorkspaceIDIn(workspaceIDs...)).
			Exec(ctx); err != nil {
			t.Errorf("cleanup secrets: %v", err)
		}
	})
}

func rpcSecretData(
	t *testing.T,
	scope secrets.Scope,
	secretID uuid.UUID,
	fields map[string]any,
) []byte {
	t.Helper()

	input := map[string]any{
		"workspaceId": scope.WorkspaceID,
	}

	if scope.ProjectID != uuid.Nil {
		input["projectId"] = scope.ProjectID
	}

	if scope.EnvironmentID != uuid.Nil {
		input["environmentId"] = scope.EnvironmentID
	}

	if secretID != uuid.Nil {
		input["secretId"] = secretID
	}

	for name, value := range fields {
		input[name] = value
	}

	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func requireSecretRPCFields(
	t *testing.T,
	data []byte,
	expected ...string,
) {
	t.Helper()

	var fields map[string]json.RawMessage

	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal("invalid secret RPC response")
	}

	if len(fields) != len(expected) {
		t.Fatal("unexpected secret RPC response fields")
	}

	for _, name := range expected {
		if _, exists := fields[name]; !exists {
			t.Fatalf("missing response field %s", name)
		}
	}
}

func requireSecretRPCSummary(
	t *testing.T,
	data []byte,
	scope secrets.Scope,
) secrets.Summary {
	t.Helper()

	requireSecretRPCFields(
		t,
		data,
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

	var result secrets.Summary

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal("invalid secret metadata")
	}

	id, err := uuid.Parse(result.ID)

	if err != nil || id == uuid.Nil ||
		result.WorkspaceID != scope.WorkspaceID.String() ||
		result.Scope != scope.Type() ||
		result.Name == "" ||
		result.LatestVersion < 1 ||
		result.CreatedAt.IsZero() ||
		result.UpdatedAt.IsZero() {
		t.Fatal("unexpected secret metadata")
	}

	if scope.ProjectID == uuid.Nil {
		if result.ProjectID != nil {
			t.Fatal("unexpected project scope")
		}
	} else if result.ProjectID == nil ||
		*result.ProjectID != scope.ProjectID.String() {
		t.Fatal("incorrect project scope")
	}

	if scope.EnvironmentID == uuid.Nil {
		if result.EnvironmentID != nil {
			t.Fatal("unexpected environment scope")
		}
	} else if result.EnvironmentID == nil ||
		*result.EnvironmentID != scope.EnvironmentID.String() {
		t.Fatal("incorrect environment scope")
	}

	return result
}

func TestSecretRPCIntegration(t *testing.T) {
	databaseURL := os.Getenv(
		"SWELLFIN_TEST_DATABASE_URL",
	)

	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("secret RPC tests require swellfin_test")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		60*time.Second,
	)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	observer, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := observer.Close(); err != nil {
			t.Errorf("close observer database: %v", err)
		}
	})

	client := store.Client

	passwordHash, err := security.HashPassword(
		"secret-integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	ownerUser := createRPCUser(t, ctx, client, passwordHash)
	adminUser := createRPCUser(t, ctx, client, passwordHash)
	memberUser := createRPCUser(t, ctx, client, passwordHash)
	viewerUser := createRPCUser(t, ctx, client, passwordHash)
	foreignUser := createRPCUser(t, ctx, client, passwordHash)

	workspace := createRPCWorkspace(t, ctx, client)
	foreignWorkspace := createRPCWorkspace(t, ctx, client)

	registerRPCSecretCleanup(
		t,
		client,
		workspace.ID,
		foreignWorkspace.ID,
	)

	memberships := []struct {
		userID      uuid.UUID
		workspaceID uuid.UUID
		role        workspacemembership.Role
	}{
		{
			ownerUser.ID,
			workspace.ID,
			workspacemembership.RoleOwner,
		},
		{
			adminUser.ID,
			workspace.ID,
			workspacemembership.RoleAdmin,
		},
		{
			memberUser.ID,
			workspace.ID,
			workspacemembership.RoleMember,
		},
		{
			viewerUser.ID,
			workspace.ID,
			workspacemembership.RoleViewer,
		},
		{
			foreignUser.ID,
			foreignWorkspace.ID,
			workspacemembership.RoleOwner,
		},
	}

	for _, membership := range memberships {
		createRPCMembership(
			t,
			ctx,
			client,
			membership.userID,
			membership.workspaceID,
			membership.role,
		)
	}

	authService, err := auth.NewService(client)
	if err != nil {
		t.Fatal(err)
	}

	workspaceService := workspaces.NewService(client)

	projectService := projects.NewService(
		client,
		workspaceService,
	)

	environmentService := environments.NewService(
		client,
		workspaceService,
	)

	secretService := secrets.NewService(
		client,
		newRPCSecretEncryption(t),
	)

	sessions := scs.New()

	router := NewRouter(
		authService,
		sessions,
		workspaceService,
		projectService,
		environmentService,
		targets.NewService(client, workspaceService),
		WithSecretService(secretService),
	)

	publisher := &secretRPCTestPublisher{}
	router.secretPublisher = publisher

	newActor := func(id uuid.UUID) secretRPCTestActor {
		return secretRPCTestActor{
			id: id,
			ctx: createRPCSession(
				t,
				ctx,
				sessions,
				id,
			),
		}
	}

	owner := newActor(ownerUser.ID)
	admin := newActor(adminUser.ID)
	member := newActor(memberUser.ID)
	viewer := newActor(viewerUser.ID)
	foreign := newActor(foreignUser.ID)

	project, err := projectService.Create(
		ctx,
		owner.id,
		workspace.ID,
		projects.CreateInput{
			Name: "Secret RPC Integration",
			Slug: "secret-rpc",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	projectID := uuid.MustParse(project.ID)

	environment, err := environmentService.Create(
		ctx,
		owner.id,
		workspace.ID,
		projectID,
		environments.CreateInput{
			Name: "Development",
			Slug: "development",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	environmentID := uuid.MustParse(environment.ID)

	workspaceScope := secrets.Scope{
		WorkspaceID: workspace.ID,
	}

	projectScope := secrets.Scope{
		WorkspaceID: workspace.ID,
		ProjectID:   projectID,
	}

	environmentScope := secrets.Scope{
		WorkspaceID:   workspace.ID,
		ProjectID:     projectID,
		EnvironmentID: environmentID,
	}

	foreignScope := secrets.Scope{
		WorkspaceID: foreignWorkspace.ID,
	}

	marker := "secret-rpc-sensitive-" + uuid.NewString()

	encodedValue := base64.StdEncoding.EncodeToString(
		[]byte(marker),
	)

	newMarker := "secret-rpc-rotated-" + uuid.NewString()

	encodedUpdate := base64.StdEncoding.EncodeToString(
		[]byte(newMarker),
	)

	requireNoSensitiveData := func(data []byte) {
		t.Helper()

		for _, value := range []string{
			marker,
			encodedValue,
			newMarker,
			encodedUpdate,
		} {
			if bytes.Contains(data, []byte(value)) {
				t.Fatal("sensitive secret material was exposed")
			}
		}
	}

	var logs bytes.Buffer

	logger, err := logging.New(
		&logs,
		logging.Options{
			Level:  "debug",
			Format: "json",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	previousLogger := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previousLogger)

	var failAction audit.Action

	client.AuditEvent.Use(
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

						if exists && action == string(failAction) {
							return nil, errors.New(marker)
						}
					}

					return next.Mutate(ctx, mutation)
				},
			)
		},
	)

	auditCount := func() int {
		t.Helper()

		count, err := observer.Client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(workspace.ID),
				auditevent.ResourceTypeEQ(
					string(audit.ResourceSecret),
				),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		return count
	}

	call := func(
		actor secretRPCTestActor,
		method string,
		data []byte,
		want error,
	) []byte {
		t.Helper()

		reply, err := router.handleRPC(
			actor.ctx,
			actor.id.String(),
			centrifuge.RPCEvent{
				Method: method,
				Data:   data,
			},
		)

		if !errors.Is(err, want) {
			t.Fatalf(
				"%s: unexpected RPC error; expected %v",
				method,
				want,
			)
		}

		if err != nil && len(reply.Data) != 0 {
			t.Fatal("RPC error returned response data")
		}

		requireNoSensitiveData(reply.Data)

		return reply.Data
	}

	withoutMutation := func(
		actor secretRPCTestActor,
		method string,
		data []byte,
		want error,
	) []byte {
		t.Helper()

		beforeEvents := publisher.calls
		beforeAudit := auditCount()

		result := call(actor, method, data, want)

		if publisher.calls != beforeEvents {
			t.Fatal("unexpected secret publication")
		}

		if auditCount() != beforeAudit {
			t.Fatal("unexpected audit event")
		}

		return result
	}

	mutate := func(
		actor secretRPCTestActor,
		method string,
		data []byte,
	) []byte {
		t.Helper()

		beforeEvents := publisher.calls
		beforeAudit := auditCount()

		publisher.onPublish = func(workspaceID uuid.UUID) {
			if workspaceID != workspace.ID {
				t.Fatal("secret event escaped its workspace")
			}

			if auditCount() != beforeAudit+1 {
				t.Fatal("publication occurred before audit commit")
			}
		}

		defer func() {
			publisher.onPublish = nil
		}()

		result := call(actor, method, data, nil)

		if publisher.calls != beforeEvents+1 {
			t.Fatal("expected exactly one secret publication")
		}

		if auditCount() != beforeAudit+1 {
			t.Fatal("expected exactly one audit event")
		}

		return result
	}

	rollback := func(
		actor secretRPCTestActor,
		method string,
		data []byte,
		action audit.Action,
	) {
		t.Helper()

		failAction = action

		defer func() {
			failAction = ""
		}()

		withoutMutation(
			actor,
			method,
			data,
			centrifuge.ErrorInternal,
		)
	}

	createRequest := func(
		scope secrets.Scope,
		name string,
	) []byte {
		t.Helper()

		return rpcSecretData(
			t,
			scope,
			uuid.Nil,
			map[string]any{
				"name":        name,
				"valueBase64": encodedValue,
			},
		)
	}

	t.Log("rejecting missing and mismatched sessions")

	listRequest := rpcSecretData(
		t,
		workspaceScope,
		uuid.Nil,
		nil,
	)

	withoutMutation(
		secretRPCTestActor{
			id:  owner.id,
			ctx: ctx,
		},
		"secret.list",
		listRequest,
		centrifuge.ErrorUnauthorized,
	)

	withoutMutation(
		secretRPCTestActor{
			id:  admin.id,
			ctx: owner.ctx,
		},
		"secret.list",
		listRequest,
		centrifuge.ErrorUnauthorized,
	)

	t.Log("restricting secret access to owners and administrators")

	for _, actor := range []secretRPCTestActor{
		member,
		viewer,
		foreign,
	} {
		withoutMutation(
			actor,
			"secret.list",
			listRequest,
			centrifuge.ErrorPermissionDenied,
		)

		withoutMutation(
			actor,
			"secret.create",
			createRequest(workspaceScope, "DATABASE_PASSWORD"),
			centrifuge.ErrorPermissionDenied,
		)
	}

	t.Log("rolling back creation when audit persistence fails")

	rollback(
		owner,
		"secret.create",
		createRequest(workspaceScope, "DATABASE_PASSWORD"),
		audit.ActionSecretCreated,
	)

	count, err := observer.Client.Secret.Query().
		Where(secret.WorkspaceIDEQ(workspace.ID)).
		Count(ctx)
	if err != nil || count != 0 {
		t.Fatal("failed creation left secret metadata")
	}

	versionCount, err := observer.Client.SecretVersion.Query().
		Where(
			secretversion.HasSecretWith(
				secret.WorkspaceIDEQ(workspace.ID),
			),
		).
		Count(ctx)
	if err != nil || versionCount != 0 {
		t.Fatal("failed creation left encrypted versions")
	}

	t.Log("creating a workspace secret")

	created := requireSecretRPCSummary(
		t,
		mutate(
			owner,
			"secret.create",
			createRequest(workspaceScope, "DATABASE_PASSWORD"),
		),
		workspaceScope,
	)

	secretID := uuid.MustParse(created.ID)

	if created.LatestVersion != 1 ||
		created.DisabledAt != nil {
		t.Fatal("unexpected initial secret state")
	}

	request := func(fields map[string]any) []byte {
		t.Helper()

		return rpcSecretData(
			t,
			workspaceScope,
			secretID,
			fields,
		)
	}

	requireState := func(
		version int64,
		disabled bool,
	) secrets.Summary {
		t.Helper()

		result := requireSecretRPCSummary(
			t,
			withoutMutation(
				admin,
				"secret.get",
				request(nil),
				nil,
			),
			workspaceScope,
		)

		if result.ID != secretID.String() ||
			result.LatestVersion != version ||
			(result.DisabledAt != nil) != disabled {
			t.Fatal("unexpected persisted secret state")
		}

		count, err := observer.Client.SecretVersion.Query().
			Where(secretversion.SecretIDEQ(secretID)).
			Count(ctx)

		if err != nil || int64(count) != version {
			t.Fatal("unexpected persisted version count")
		}

		return result
	}

	version, err := observer.Client.SecretVersion.Query().
		Where(secretversion.SecretIDEQ(secretID)).
		Only(ctx)
	if err != nil {
		t.Fatal(err)
	}

	requireNoSensitiveData(version.Ciphertext)
	requireNoSensitiveData(version.WrappedKey)

	if len(version.Ciphertext) <= len(marker) ||
		len(version.WrappedKey) == 0 {
		t.Fatal("secret is not stored as an encrypted envelope")
	}

	t.Log("enforcing scope isolation")

	projectSecret := requireSecretRPCSummary(
		t,
		mutate(
			admin,
			"secret.create",
			createRequest(projectScope, "DATABASE_PASSWORD"),
		),
		projectScope,
	)

	environmentSecret := requireSecretRPCSummary(
		t,
		mutate(
			admin,
			"secret.create",
			createRequest(environmentScope, "DATABASE_PASSWORD"),
		),
		environmentScope,
	)

	for _, item := range []struct {
		scope secrets.Scope
		id    string
	}{
		{workspaceScope, created.ID},
		{projectScope, projectSecret.ID},
		{environmentScope, environmentSecret.ID},
	} {
		data := withoutMutation(
			admin,
			"secret.list",
			rpcSecretData(t, item.scope, uuid.Nil, nil),
			nil,
		)

		requireSecretRPCFields(t, data, "secrets")

		var result struct {
			Secrets []json.RawMessage `json:"secrets"`
		}

		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}

		if len(result.Secrets) != 1 {
			t.Fatal("secret list crossed scope boundaries")
		}

		summary := requireSecretRPCSummary(
			t,
			result.Secrets[0],
			item.scope,
		)

		if summary.ID != item.id {
			t.Fatal("unexpected secret list result")
		}
	}

	withoutMutation(
		admin,
		"secret.get",
		rpcSecretData(t, projectScope, secretID, nil),
		errSecretNotFound,
	)

	withoutMutation(
		admin,
		"secret.get",
		rpcSecretData(t, environmentScope, secretID, nil),
		errSecretNotFound,
	)

	withoutMutation(
		foreign,
		"secret.get",
		rpcSecretData(t, foreignScope, secretID, nil),
		errSecretNotFound,
	)

	t.Log("rejecting unauthorized secret operations")

	for _, actor := range []secretRPCTestActor{
		member,
		viewer,
		foreign,
	} {
		for _, method := range []string{
			"secret.get",
			"secret.versions",
			"secret.disable",
			"secret.enable",
		} {
			withoutMutation(
				actor,
				method,
				request(nil),
				centrifuge.ErrorPermissionDenied,
			)
		}

		withoutMutation(
			actor,
			"secret.updateValue",
			request(map[string]any{
				"valueBase64": encodedUpdate,
			}),
			centrifuge.ErrorPermissionDenied,
		)

		withoutMutation(
			actor,
			"secret.delete",
			request(map[string]any{
				"confirmationName": "DATABASE_PASSWORD",
			}),
			centrifuge.ErrorPermissionDenied,
		)
	}

	withoutMutation(
		owner,
		"secret.reveal",
		request(nil),
		centrifuge.ErrorMethodNotFound,
	)

	requireState(1, false)

	t.Log("rotating secret value transactionally")

	updateRequest := request(map[string]any{
		"valueBase64": encodedUpdate,
	})

	rollback(
		admin,
		"secret.updateValue",
		updateRequest,
		audit.ActionSecretValueUpdated,
	)

	requireState(1, false)

	updated := requireSecretRPCSummary(
		t,
		mutate(
			admin,
			"secret.updateValue",
			updateRequest,
		),
		workspaceScope,
	)

	if updated.LatestVersion != 2 {
		t.Fatal("secret rotation did not create a new version")
	}

	requireState(2, false)

	t.Log("returning metadata-only version history")

	versionData := withoutMutation(
		admin,
		"secret.versions",
		request(nil),
		nil,
	)

	requireSecretRPCFields(t, versionData, "versions")

	var history struct {
		Versions []json.RawMessage `json:"versions"`
	}

	if err := json.Unmarshal(versionData, &history); err != nil {
		t.Fatal(err)
	}

	if len(history.Versions) != 2 {
		t.Fatal("unexpected version history length")
	}

	seenVersions := make(map[int64]bool)

	for _, data := range history.Versions {
		requireSecretRPCFields(
			t,
			data,
			"id",
			"version",
			"createdAt",
		)

		var summary secrets.VersionSummary

		if err := json.Unmarshal(data, &summary); err != nil {
			t.Fatal(err)
		}

		if summary.ID == "" ||
			summary.CreatedAt.IsZero() {
			t.Fatal("invalid version metadata")
		}

		seenVersions[summary.Version] = true
	}

	if !seenVersions[1] || !seenVersions[2] {
		t.Fatal("historical secret versions are missing")
	}

	t.Log("disabling a secret with rollback and idempotence")

	rollback(
		admin,
		"secret.disable",
		request(nil),
		audit.ActionSecretDisabled,
	)

	requireState(2, false)

	mutate(admin, "secret.disable", request(nil))

	requireState(2, true)

	withoutMutation(
		admin,
		"secret.disable",
		request(nil),
		nil,
	)

	t.Log("enabling a secret with rollback and idempotence")

	rollback(
		admin,
		"secret.enable",
		request(nil),
		audit.ActionSecretEnabled,
	)

	requireState(2, true)

	mutate(admin, "secret.enable", request(nil))

	requireState(2, false)

	withoutMutation(
		admin,
		"secret.enable",
		request(nil),
		nil,
	)

	t.Log("preserving committed state when broker publication fails")

	publisher.err = errors.New(marker)

	mutate(admin, "secret.disable", request(nil))

	publisher.err = nil

	requireState(2, true)

	t.Log("enforcing permanent deletion safeguards")

	deleteRequest := request(map[string]any{
		"confirmationName": "DATABASE_PASSWORD",
	})

	withoutMutation(
		admin,
		"secret.delete",
		deleteRequest,
		centrifuge.ErrorPermissionDenied,
	)

	withoutMutation(
		owner,
		"secret.delete",
		request(map[string]any{
			"confirmationName": "WRONG_NAME",
		}),
		centrifuge.ErrorBadRequest,
	)

	rollback(
		owner,
		"secret.delete",
		deleteRequest,
		audit.ActionSecretDeleted,
	)

	requireState(2, true)

	deleteReply := mutate(
		owner,
		"secret.delete",
		deleteRequest,
	)

	requireSecretRPCFields(
		t,
		deleteReply,
		"workspaceId",
		"secretId",
	)

	if _, err := observer.Client.Secret.Get(
		ctx,
		secretID,
	); !ent.IsNotFound(err) {
		t.Fatal("deleted secret still exists")
	}

	count, err = observer.Client.SecretVersion.Query().
		Where(secretversion.SecretIDEQ(secretID)).
		Count(ctx)

	if err != nil || count != 0 {
		t.Fatal("deleted secret still has encrypted versions")
	}

	withoutMutation(
		owner,
		"secret.get",
		request(nil),
		errSecretNotFound,
	)

	t.Log("preserving historical audit events")

	events, err := observer.Client.AuditEvent.Query().
		Where(
			auditevent.WorkspaceIDEQ(workspace.ID),
			auditevent.ResourceIDEQ(secretID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceSecret),
			),
		).
		All(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(events) != 6 {
		t.Fatalf(
			"expected six historical audit events, got %d",
			len(events),
		)
	}

	for _, event := range events {
		if event.RequestID == nil ||
			*event.RequestID == uuid.Nil ||
			event.ActorID == nil ||
			event.ActorType != auditevent.ActorTypeUser ||
			event.Outcome != auditevent.OutcomeSuccess {
			t.Fatal("invalid secret audit event")
		}

		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}

		requireNoSensitiveData(data)
	}

	t.Log("revalidating privileged subscription permissions")

	channel := realtime.SecretChannel(workspace.ID)

	for _, actor := range []secretRPCTestActor{
		owner,
		admin,
	} {
		if err := router.authorizeWorkspaceSubscription(
			actor.ctx,
			actor.id.String(),
			channel,
		); err != nil {
			t.Fatal("privileged secret subscription was rejected")
		}
	}

	for _, actor := range []secretRPCTestActor{
		member,
		viewer,
		foreign,
	} {
		err := router.authorizeWorkspaceSubscription(
			actor.ctx,
			actor.id.String(),
			channel,
		)

		if !errors.Is(
			err,
			centrifuge.ErrorPermissionDenied,
		) {
			t.Fatal("unauthorized secret subscription was accepted")
		}
	}

	_, err = client.WorkspaceMembership.Update().
		Where(
			workspacemembership.WorkspaceIDEQ(workspace.ID),
			workspacemembership.UserIDEQ(admin.id),
		).
		SetRole(workspacemembership.RoleViewer).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	withoutMutation(
		admin,
		"secret.list",
		listRequest,
		centrifuge.ErrorPermissionDenied,
	)

	err = router.authorizeWorkspaceSubscription(
		admin.ctx,
		admin.id.String(),
		channel,
	)

	if !errors.Is(err, centrifuge.ErrorPermissionDenied) {
		t.Fatal("downgraded administrator retained secret access")
	}

	t.Log("rejecting invalidated sessions")

	if err := sessions.Store.Delete(
		sessionToken(owner.ctx),
	); err != nil {
		t.Fatal(err)
	}

	withoutMutation(
		owner,
		"secret.list",
		listRequest,
		centrifuge.ErrorUnauthorized,
	)

	err = router.authorizeWorkspaceSubscription(
		owner.ctx,
		owner.id.String(),
		channel,
	)

	if !errors.Is(err, centrifuge.ErrorUnauthorized) {
		t.Fatal("invalidated session retained subscription access")
	}

	t.Log("verifying log redaction")

	requireNoSensitiveData(logs.Bytes())
}
