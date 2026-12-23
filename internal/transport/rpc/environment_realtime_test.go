package rpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/centrifugal/centrifuge"
	centrifugeclient "github.com/centrifugal/centrifuge-go"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestDistributedEnvironmentEvents(t *testing.T) {
	databaseURL, valkeyURL := distributedTestURLs(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		45*time.Second,
	)
	defer cancel()

	nodeA := newDistributedTestNode(
		t,
		ctx,
		databaseURL,
		valkeyURL,
	)

	nodeB := newDistributedTestNode(
		t,
		ctx,
		databaseURL,
		valkeyURL,
	)

	passwordHash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	owner := createRPCUser(
		t, ctx, nodeA.client, passwordHash,
	)

	admin := createRPCUser(
		t, ctx, nodeA.client, passwordHash,
	)

	viewer := createRPCUser(
		t, ctx, nodeA.client, passwordHash,
	)

	workspace := createRPCWorkspace(
		t, ctx, nodeA.client,
	)

	foreignWorkspace := createRPCWorkspace(
		t, ctx, nodeA.client,
	)

	registerRPCEnvironmentCleanup(
		t,
		nodeA.client,
		workspace.ID,
		foreignWorkspace.ID,
	)

	createRPCMembership(
		t,
		ctx,
		nodeA.client,
		owner.ID,
		workspace.ID,
		workspacemembership.RoleOwner,
	)

	createRPCMembership(
		t,
		ctx,
		nodeA.client,
		admin.ID,
		workspace.ID,
		workspacemembership.RoleAdmin,
	)

	createRPCMembership(
		t,
		ctx,
		nodeA.client,
		viewer.ID,
		workspace.ID,
		workspacemembership.RoleViewer,
	)

	createRPCMembership(
		t,
		ctx,
		nodeA.client,
		viewer.ID,
		foreignWorkspace.ID,
		workspacemembership.RoleViewer,
	)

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

	viewerToken := createDistributedSession(
		t,
		ctx,
		nodeB.sessions,
		viewer.ID,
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

	viewerClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		viewerToken,
	)

	createdProject := createDistributedProject(
		t,
		ctx,
		ownerClient,
		workspace.ID,
		"environment-events",
	)

	projectID := rpcLifecycleProjectID(
		t,
		createdProject,
	)

	eventsA := newDistributedSubscription(
		t,
		ownerClient,
		workspace.ID,
	)

	eventsB := newDistributedSubscription(
		t,
		viewerClient,
		workspace.ID,
	)

	foreignEvents := newDistributedSubscription(
		t,
		viewerClient,
		foreignWorkspace.ID,
	)

	eventsA.requireSubscribed(t, ctx)
	eventsB.requireSubscribed(t, ctx)
	foreignEvents.requireSubscribed(t, ctx)

	requireEvents := func(
		eventType realtime.WorkspaceEventType,
	) {
		t.Helper()

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsA,
			eventType,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsB,
			eventType,
		)

		foreignEvents.requireNoPublication(t, ctx)
	}

	requireNoEvents := func() {
		t.Helper()

		eventsA.requireNoPublication(t, ctx)
		eventsB.requireNoPublication(t, ctx)
		foreignEvents.requireNoPublication(t, ctx)
	}

	var environmentID uuid.UUID

	call := func(
		client *centrifugeclient.Client,
		method string,
		fields map[string]any,
	) []byte {
		t.Helper()

		reply, err := client.RPC(
			ctx,
			method,
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				environmentID,
				fields,
			),
		)
		if err != nil {
			t.Fatalf("%s failed: %v", method, err)
		}

		return reply.Data
	}

	requireViewerState := func(
		expectedSlug string,
		archived bool,
	) {
		t.Helper()

		data := call(
			viewerClient,
			"environment.get",
			nil,
		)

		result := requireRPCEnvironmentReply(
			t,
			data,
			workspace.ID,
			projectID,
		)

		if result.ID != environmentID.String() ||
			result.Slug != expectedSlug ||
			(result.ArchivedAt != nil) != archived {
			t.Fatalf(
				"unexpected viewer state: %+v",
				result,
			)
		}

		for _, filter := range []bool{false, true} {
			reply, err := viewerClient.RPC(
				ctx,
				"environment.list",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.Nil,
					map[string]any{
						"archived": filter,
					},
				),
			)
			if err != nil {
				t.Fatal(err)
			}

			var expected []string

			if filter == archived {
				expected = []string{expectedSlug}
			}

			requireRPCEnvironmentList(
				t,
				reply.Data,
				workspace.ID,
				projectID,
				filter,
				expected...,
			)
		}
	}

	t.Log("creating environment on node A")

	data := call(
		ownerClient,
		"environment.create",
		map[string]any{
			"name":        "Development",
			"slug":        "development",
			"description": "Initial environment",
		},
	)

	created := requireRPCEnvironmentReply(
		t,
		data,
		workspace.ID,
		projectID,
	)

	environmentID = uuid.MustParse(created.ID)

	requireEvents(
		realtime.EventEnvironmentCreated,
	)

	requireViewerState("development", false)

	requireRPCEnvironmentAudit(
		t,
		ctx,
		nodeB.client,
		environmentID,
		workspace.ID,
		owner.ID,
		audit.ActionEnvironmentCreated,
	)

	t.Log("rejecting unauthorized environment operations")

	updateInput := map[string]any{
		"name":        "Production",
		"slug":        "production",
		"description": "Updated on node B",
	}

	_, err = viewerClient.RPC(
		ctx,
		"environment.update",
		rpcEnvironmentData(
			t,
			workspace.ID,
			projectID,
			environmentID,
			updateInput,
		),
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorPermissionDenied.Code,
	)

	_, err = viewerClient.RPC(
		ctx,
		"environment.get",
		rpcEnvironmentData(
			t,
			foreignWorkspace.ID,
			projectID,
			environmentID,
			nil,
		),
	)

	requireWebSocketErrorCode(
		t,
		err,
		errEnvironmentNotFound.Code,
	)

	requireNoEvents()

	t.Log("updating environment on node B")

	data = call(
		adminClient,
		"environment.update",
		updateInput,
	)

	updated := requireRPCEnvironmentReply(
		t,
		data,
		workspace.ID,
		projectID,
	)

	if updated.ID != created.ID ||
		updated.Slug != "production" {
		t.Fatal("unexpected environment update")
	}

	requireEvents(
		realtime.EventEnvironmentUpdated,
	)

	requireViewerState("production", false)

	requireRPCEnvironmentAudit(
		t,
		ctx,
		nodeA.client,
		environmentID,
		workspace.ID,
		admin.ID,
		audit.ActionEnvironmentUpdated,
	)

	t.Log("ensuring unchanged update publishes nothing")

	call(
		adminClient,
		"environment.update",
		updateInput,
	)

	requireNoEvents()

	t.Log("archiving environment on node B")

	call(
		adminClient,
		"environment.archive",
		nil,
	)

	requireEvents(
		realtime.EventEnvironmentArchived,
	)

	requireViewerState("production", true)

	requireRPCEnvironmentAudit(
		t,
		ctx,
		nodeA.client,
		environmentID,
		workspace.ID,
		admin.ID,
		audit.ActionEnvironmentArchived,
	)

	t.Log("restoring environment on node A")

	call(
		ownerClient,
		"environment.restore",
		nil,
	)

	requireEvents(
		realtime.EventEnvironmentRestored,
	)

	requireViewerState("production", false)

	requireRPCEnvironmentAudit(
		t,
		ctx,
		nodeB.client,
		environmentID,
		workspace.ID,
		owner.ID,
		audit.ActionEnvironmentRestored,
	)

	t.Log("archiving environment before deletion")

	call(
		ownerClient,
		"environment.archive",
		nil,
	)

	requireEvents(
		realtime.EventEnvironmentArchived,
	)

	requireViewerState("production", true)

	t.Log("rejecting unauthorized deletion")

	deleteInput := rpcEnvironmentData(
		t,
		workspace.ID,
		projectID,
		environmentID,
		map[string]any{
			"confirmationSlug": "production",
		},
	)

	_, err = adminClient.RPC(
		ctx,
		"environment.delete",
		deleteInput,
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorPermissionDenied.Code,
	)

	_, err = viewerClient.RPC(
		ctx,
		"environment.delete",
		deleteInput,
	)

	requireWebSocketErrorCode(
		t,
		err,
		centrifuge.ErrorPermissionDenied.Code,
	)

	requireNoEvents()
	requireViewerState("production", true)

	t.Log("permanently deleting environment on node A")

	reply, err := ownerClient.RPC(
		ctx,
		"environment.delete",
		deleteInput,
	)
	if err != nil {
		t.Fatal(err)
	}

	var deleted environments.DeleteResult

	if err := json.Unmarshal(
		reply.Data,
		&deleted,
	); err != nil {
		t.Fatal(err)
	}

	if deleted.EnvironmentID != environmentID.String() ||
		deleted.ProjectID != projectID.String() ||
		deleted.WorkspaceID != workspace.ID.String() {
		t.Fatalf(
			"unexpected deletion response: %+v",
			deleted,
		)
	}

	requireEvents(
		realtime.EventEnvironmentDeleted,
	)

	_, err = nodeB.client.Environment.Get(
		ctx,
		environmentID,
	)
	if !ent.IsNotFound(err) {
		t.Fatalf(
			"node B did not observe committed deletion: %v",
			err,
		)
	}

	_, err = viewerClient.RPC(
		ctx,
		"environment.get",
		rpcEnvironmentData(
			t,
			workspace.ID,
			projectID,
			environmentID,
			nil,
		),
	)

	requireWebSocketErrorCode(
		t,
		err,
		errEnvironmentNotFound.Code,
	)

	for _, filter := range []bool{false, true} {
		reply, err := viewerClient.RPC(
			ctx,
			"environment.list",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				uuid.Nil,
				map[string]any{
					"archived": filter,
				},
			),
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCEnvironmentList(
			t,
			reply.Data,
			workspace.ID,
			projectID,
			filter,
		)
	}

	t.Log("rejecting repeated deletion")

	_, err = ownerClient.RPC(
		ctx,
		"environment.delete",
		deleteInput,
	)

	requireWebSocketErrorCode(
		t,
		err,
		errEnvironmentNotFound.Code,
	)

	requireNoEvents()

	requireRPCEnvironmentAudit(
		t,
		ctx,
		nodeB.client,
		environmentID,
		workspace.ID,
		owner.ID,
		audit.ActionEnvironmentDeleted,
	)

	requireRPCEnvironmentAuditCount(
		t,
		ctx,
		nodeB.client,
		environmentID,
		6,
	)
}
