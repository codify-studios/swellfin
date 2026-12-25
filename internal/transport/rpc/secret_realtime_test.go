package rpc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/centrifugal/centrifuge"
	centrifugeclient "github.com/centrifugal/centrifuge-go"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/secrets"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/secretversion"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/security/encryption"
)

func TestDistributedSecretEvents(t *testing.T) {
	databaseURL, valkeyURL := distributedTestURLs(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		150*time.Second,
	)
	defer cancel()

	encryptionService := newRPCSecretEncryption(t)

	configure := func(router *Router, client *ent.Client) {
		WithSecretService(
			secrets.NewService(
				client,
				encryptionService,
			),
		)(router)
	}

	nodeA := newDistributedTestNode(
		t,
		ctx,
		databaseURL,
		valkeyURL,
		configure,
	)

	nodeB := newDistributedTestNode(
		t,
		ctx,
		databaseURL,
		valkeyURL,
		configure,
	)

	if nodeA.endpoint == nodeB.endpoint {
		t.Fatal("expected independent backend instances")
	}

	passwordHash, err := security.HashPassword(
		"distributed-secret-integration-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	owner := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	admin := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	member := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	viewer := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	foreignOwner := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	workspace := createRPCWorkspace(
		t,
		ctx,
		nodeA.client,
	)

	foreignWorkspace := createRPCWorkspace(
		t,
		ctx,
		nodeA.client,
	)

	registerRPCSecretCleanup(
		t,
		nodeA.client,
		workspace.ID,
		foreignWorkspace.ID,
	)

	memberships := []struct {
		userID      uuid.UUID
		workspaceID uuid.UUID
		role        workspacemembership.Role
	}{
		{
			owner.ID,
			workspace.ID,
			workspacemembership.RoleOwner,
		},
		{
			admin.ID,
			workspace.ID,
			workspacemembership.RoleAdmin,
		},
		{
			member.ID,
			workspace.ID,
			workspacemembership.RoleMember,
		},
		{
			viewer.ID,
			workspace.ID,
			workspacemembership.RoleViewer,
		},
		{
			foreignOwner.ID,
			foreignWorkspace.ID,
			workspacemembership.RoleOwner,
		},
	}

	for _, membership := range memberships {
		createRPCMembership(
			t,
			ctx,
			nodeA.client,
			membership.userID,
			membership.workspaceID,
			membership.role,
		)
	}

	ownerToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		owner.ID,
	)

	adminToken := createDistributedSession(
		t,
		ctx,
		nodeB.sessions,
		admin.ID,
	)

	memberToken := createDistributedSession(
		t,
		ctx,
		nodeB.sessions,
		member.ID,
	)

	viewerToken := createDistributedSession(
		t,
		ctx,
		nodeB.sessions,
		viewer.ID,
	)

	foreignToken := createDistributedSession(
		t,
		ctx,
		nodeB.sessions,
		foreignOwner.ID,
	)

	ownerClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeA.endpoint,
		nodeA.sessions.Cookie.Name,
		ownerToken,
	)

	adminClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		adminToken,
	)

	memberClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		memberToken,
	)

	viewerClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		viewerToken,
	)

	foreignClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		foreignToken,
	)

	scope := secrets.Scope{
		WorkspaceID: workspace.ID,
	}

	secretChannel := realtime.SecretChannel(
		workspace.ID,
	)

	t.Log("subscribing privileged clients across backend nodes")

	ownerEvents := newDistributedChannelSubscription(
		t,
		ownerClient,
		secretChannel,
	)

	adminEvents := newDistributedChannelSubscription(
		t,
		adminClient,
		secretChannel,
	)

	foreignEvents := newDistributedChannelSubscription(
		t,
		foreignClient,
		realtime.SecretChannel(foreignWorkspace.ID),
	)

	ownerEvents.requireSubscribed(t, ctx)
	adminEvents.requireSubscribed(t, ctx)
	foreignEvents.requireSubscribed(t, ctx)

	adminWorkspaceEvents := newDistributedSubscription(
		t,
		adminClient,
		workspace.ID,
	)

	memberEvents := newDistributedSubscription(
		t,
		memberClient,
		workspace.ID,
	)

	viewerEvents := newDistributedSubscription(
		t,
		viewerClient,
		workspace.ID,
	)

	adminWorkspaceEvents.requireSubscribed(t, ctx)
	memberEvents.requireSubscribed(t, ctx)
	viewerEvents.requireSubscribed(t, ctx)

	t.Log("rejecting unauthorized secret channel subscriptions")

	for _, client := range []*centrifugeclient.Client{
		memberClient,
		viewerClient,
		foreignClient,
	} {
		rejected := newDistributedChannelSubscription(
			t,
			client,
			secretChannel,
		)

		rejected.requirePermissionDenied(t, ctx)
	}

	call := func(
		client *centrifugeclient.Client,
		method string,
		data []byte,
	) []byte {
		t.Helper()

		reply, err := client.RPC(
			ctx,
			method,
			data,
		)
		if err != nil {
			t.Fatalf("%s failed: %v", method, err)
		}

		return reply.Data
	}

	requireSecretEvent := func(
		subscription *distributedSubscription,
	) {
		t.Helper()

		requireDistributedLifecycleEvent(
			t,
			ctx,
			subscription,
			realtime.WorkspaceEventType("secret.changed"),
		)
	}

	requireIsolatedEvents := func() {
		t.Helper()

		adminWorkspaceEvents.requireNoPublication(t, ctx)
		memberEvents.requireNoPublication(t, ctx)
		viewerEvents.requireNoPublication(t, ctx)
		foreignEvents.requireNoPublication(t, ctx)
	}

	requireEvents := func() {
		t.Helper()

		requireSecretEvent(ownerEvents)
		requireSecretEvent(adminEvents)
		requireIsolatedEvents()
	}

	requireNoEvents := func() {
		t.Helper()

		ownerEvents.requireNoPublication(t, ctx)
		adminEvents.requireNoPublication(t, ctx)
		requireIsolatedEvents()
	}

	t.Log("rejecting client-side secret publication")

	_, err = ownerClient.Publish(
		ctx,
		secretChannel,
		[]byte(`{"type":"secret.changed"}`),
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorPermissionDenied.Code,
	)

	requireNoEvents()

	t.Log("creating a maximum-size secret over WebSocket")

	maximumValue := bytes.Repeat(
		[]byte{'x'},
		encryption.MaxSecretBytes,
	)
	defer clear(maximumValue)

	createData := rpcSecretData(
		t,
		scope,
		uuid.Nil,
		map[string]any{
			"name": "DEPLOYMENT_SECRET",
			"valueBase64": base64.StdEncoding.EncodeToString(
				maximumValue,
			),
		},
	)

	created := requireSecretRPCSummary(
		t,
		call(
			ownerClient,
			"secret.create",
			createData,
		),
		scope,
	)

	secretID := uuid.MustParse(created.ID)

	requireEvents()

	record, err := nodeB.client.SecretVersion.Query().
		Where(secretversion.SecretIDEQ(secretID)).
		Only(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(record.Ciphertext) != encryption.MaxSecretBytes+28 {
		t.Fatal("maximum-size secret was truncated")
	}

	if bytes.Contains(record.Ciphertext, maximumValue) {
		t.Fatal("secret value was stored in plaintext")
	}

	request := func(fields map[string]any) []byte {
		t.Helper()

		return rpcSecretData(
			t,
			scope,
			secretID,
			fields,
		)
	}

	requireState := func(
		client *centrifugeclient.Client,
		version int64,
		disabled bool,
	) {
		t.Helper()

		result := requireSecretRPCSummary(
			t,
			call(
				client,
				"secret.get",
				request(nil),
			),
			scope,
		)

		if result.ID != secretID.String() ||
			result.LatestVersion != version ||
			(result.DisabledAt != nil) != disabled {
			t.Fatal("unexpected secret state across backend nodes")
		}
	}

	t.Log("reloading committed secret metadata on node B")

	requireState(adminClient, 1, false)

	t.Log("rejecting cross-workspace and unauthorized RPC requests")

	for _, client := range []*centrifugeclient.Client{
		memberClient,
		viewerClient,
		foreignClient,
	} {
		_, err := client.RPC(
			ctx,
			"secret.get",
			request(nil),
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorPermissionDenied.Code,
		)

		_, err = client.RPC(
			ctx,
			"secret.disable",
			request(nil),
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorPermissionDenied.Code,
		)
	}

	requireNoEvents()

	t.Log("rotating secret value on node B")

	rotatedValue := base64.StdEncoding.EncodeToString(
		[]byte("rotated-" + uuid.NewString()),
	)

	updated := requireSecretRPCSummary(
		t,
		call(
			adminClient,
			"secret.updateValue",
			request(map[string]any{
				"valueBase64": rotatedValue,
			}),
		),
		scope,
	)

	if updated.LatestVersion != 2 {
		t.Fatal("secret rotation failed")
	}

	requireEvents()
	requireState(ownerClient, 2, false)

	t.Log("disabling a secret on node A")

	call(
		ownerClient,
		"secret.disable",
		request(nil),
	)

	requireEvents()
	requireState(adminClient, 2, true)

	t.Log("ensuring unchanged requests publish nothing")

	call(
		adminClient,
		"secret.disable",
		request(nil),
	)

	requireNoEvents()

	t.Log("enabling a secret on node B")

	call(
		adminClient,
		"secret.enable",
		request(nil),
	)

	requireEvents()
	requireState(ownerClient, 2, false)

	t.Log("revoking administrator privileges on node A")

	_, err = nodeA.client.WorkspaceMembership.Update().
		Where(
			workspacemembership.WorkspaceIDEQ(workspace.ID),
			workspacemembership.UserIDEQ(admin.ID),
		).
		SetRole(workspacemembership.RoleViewer).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	_, err = adminClient.RPC(
		ctx,
		"secret.get",
		request(nil),
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorPermissionDenied.Code,
	)

	_, err = adminClient.RPC(
		ctx,
		"secret.updateValue",
		request(map[string]any{
			"valueBase64": rotatedValue,
		}),
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorPermissionDenied.Code,
	)

	t.Log("waiting for server-side secret subscription revalidation")

	refreshCtx, refreshCancel := context.WithTimeout(
		ctx,
		100*time.Second,
	)
	defer refreshCancel()

	refreshStartedAt := time.Now()

	select {
	case event := <-adminEvents.unsubscribed:
		t.Logf(
			"revoked secret subscription ended after %s, code=%d",
			time.Since(refreshStartedAt).Round(time.Millisecond),
			event.Code,
		)

	case <-refreshCtx.Done():
		t.Fatal("revoked secret subscription remained active")
	}

	t.Log("verifying existing privileged subscriptions remain active")

	call(
		ownerClient,
		"secret.disable",
		request(nil),
	)

	requireSecretEvent(ownerEvents)
	requireIsolatedEvents()

	select {
	case <-adminEvents.publications:
		t.Fatal("revoked subscriber received a secret event")

	case <-time.After(500 * time.Millisecond):

	case <-ctx.Done():
		t.Fatal("revocation isolation check timed out")
	}

	t.Log("rejecting renewed secret subscriptions after role downgrade")

	downgradedClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		adminToken,
	)

	rejected := newDistributedChannelSubscription(
		t,
		downgradedClient,
		secretChannel,
	)

	rejected.requirePermissionDenied(t, ctx)

	t.Log("preserving ordinary workspace subscriptions")

	createDistributedProject(
		t,
		ctx,
		ownerClient,
		workspace.ID,
		"secret-refresh-project",
	)

	adminWorkspaceEvents.requireProjectEvent(t, ctx)
	memberEvents.requireProjectEvent(t, ctx)
	viewerEvents.requireProjectEvent(t, ctx)

	ownerEvents.requireNoPublication(t, ctx)

	t.Log("deleting the disabled secret")

	deleteReply := call(
		ownerClient,
		"secret.delete",
		request(map[string]any{
			"confirmationName": "DEPLOYMENT_SECRET",
		}),
	)

	requireSecretRPCFields(
		t,
		deleteReply,
		"workspaceId",
		"secretId",
	)

	requireSecretEvent(ownerEvents)
	requireIsolatedEvents()

	select {
	case <-adminEvents.publications:
		t.Fatal("revoked subscriber received deletion notification")

	case <-time.After(500 * time.Millisecond):

	case <-ctx.Done():
		t.Fatal("deletion isolation check timed out")
	}

	t.Log("verifying committed audit history from node B")

	events, err := nodeB.client.AuditEvent.Query().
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
			"expected six secret audit events, got %d",
			len(events),
		)
	}

	for _, event := range events {
		if event.RequestID == nil ||
			*event.RequestID == uuid.Nil {
			t.Fatal("secret audit event lacks request correlation")
		}

		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}

		if bytes.Contains(data, []byte(rotatedValue)) {
			t.Fatal("audit event exposed secret material")
		}
	}

	t.Log("rejecting invalidated sessions across backend nodes")

	ownerClientOnB := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		ownerToken,
	)

	if err := nodeA.sessions.Store.Delete(
		ownerToken,
	); err != nil {
		t.Fatal(err)
	}

	_, err = ownerClientOnB.RPC(
		ctx,
		"secret.list",
		rpcSecretData(
			t,
			scope,
			uuid.Nil,
			nil,
		),
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorUnauthorized.Code,
	)
}
