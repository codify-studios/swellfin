package rpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/centrifugal/centrifuge"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestDistributedProjectLifecycleEvents(t *testing.T) {
	databaseURL, valkeyURL := distributedTestURLs(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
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

	viewer := createRPCUser(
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
		nodeA.sessions,
		admin.ID,
	)

	viewerToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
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

	created := createDistributedProject(
		t,
		ctx,
		ownerClient,
		workspace.ID,
		"lifecycle-project",
	)

	projectID := rpcLifecycleProjectID(t, created)

	input := projectGetRequestData(
		t,
		workspace.ID,
		projectID,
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

	requireNoEvents := func(t *testing.T) {
		t.Helper()

		eventsA.requireNoPublication(t, ctx)
		eventsB.requireNoPublication(t, ctx)
		foreignEvents.requireNoPublication(t, ctx)
	}

	requireViewerState := func(t *testing.T, archived bool) {
		t.Helper()

		reply, err := viewerClient.RPC(
			ctx,
			"project.get",
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			created,
			archived,
		)

		active := []projects.Summary{created}
		archivedProjects := []projects.Summary{}

		if archived {
			active = []projects.Summary{}
			archivedProjects = []projects.Summary{created}
		}

		reply, err = viewerClient.RPC(
			ctx,
			"project.list",
			rpcLifecycleListData(
				t,
				workspace.ID,
				false,
			),
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleList(
			t,
			reply.Data,
			active,
			false,
		)

		reply, err = viewerClient.RPC(
			ctx,
			"project.list",
			rpcLifecycleListData(
				t,
				workspace.ID,
				true,
			),
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleList(
			t,
			reply.Data,
			archivedProjects,
			true,
		)
	}

	t.Run("delivers project archived from node A to node B", func(t *testing.T) {
		reply, err := ownerClient.RPC(
			ctx,
			"project.archive",
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			created,
			true,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsA,
			realtime.EventProjectArchived,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsB,
			realtime.EventProjectArchived,
		)

		foreignEvents.requireNoPublication(
			t,
			ctx,
		)

		requireRPCProjectLifecycleAudit(
			t,
			ctx,
			nodeB.client,
			projectID,
			workspace.ID,
			owner.ID,
			audit.ActionProjectArchived,
		)
	})

	t.Run("viewer reloads archived project details and lists", func(t *testing.T) {
		requireViewerState(t, true)
	})

	t.Run("repeated archive publishes no events", func(t *testing.T) {
		reply, err := adminClient.RPC(
			ctx,
			"project.archive",
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			created,
			true,
		)

		requireNoEvents(t)

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			nodeB.client,
			projectID,
			1,
		)
	})

	t.Run("viewer cannot archive or restore projects", func(t *testing.T) {
		for _, method := range []string{
			"project.archive",
			"project.restore",
		} {
			t.Run(method, func(t *testing.T) {
				_, err := viewerClient.RPC(
					ctx,
					method,
					input,
				)

				requireWebSocketErrorCode(
					t,
					err,
					centrifuge.ErrorPermissionDenied.Code,
				)
			})
		}

		requireNoEvents(t)
		requireViewerState(t, true)

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			nodeA.client,
			projectID,
			1,
		)
	})

	t.Run("archived project cannot be edited over WebSocket", func(t *testing.T) {
		_, err := ownerClient.RPC(
			ctx,
			"project.update",
			projectUpdateRequestData(
				t,
				workspace.ID,
				projectID,
				projects.UpdateInput{
					Name:        "Forbidden update",
					Slug:        "forbidden-update",
					Description: "Must not be persisted",
				},
			),
		)

		requireWebSocketErrorCode(
			t,
			err,
			errProjectConflict.Code,
		)

		requireNoEvents(t)
		requireViewerState(t, true)
	})

	t.Run("delivers project restored from node B to node A", func(t *testing.T) {
		reply, err := adminClient.RPC(
			ctx,
			"project.restore",
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			created,
			false,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsA,
			realtime.EventProjectRestored,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsB,
			realtime.EventProjectRestored,
		)

		foreignEvents.requireNoPublication(
			t,
			ctx,
		)

		reply, err = ownerClient.RPC(
			ctx,
			"project.get",
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			created,
			false,
		)

		requireRPCProjectLifecycleAudit(
			t,
			ctx,
			nodeA.client,
			projectID,
			workspace.ID,
			admin.ID,
			audit.ActionProjectRestored,
		)
	})

	t.Run("viewer reloads restored project details and lists", func(t *testing.T) {
		requireViewerState(t, false)
	})

	t.Run("repeated restore publishes no events", func(t *testing.T) {
		reply, err := ownerClient.RPC(
			ctx,
			"project.restore",
			input,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			created,
			false,
		)

		requireNoEvents(t)
	})

	t.Run("records exactly one archive and one restore audit event", func(t *testing.T) {
		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			nodeA.client,
			projectID,
			2,
		)

		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			nodeB.client,
			projectID,
			0,
		)
	})
}

func requireDistributedLifecycleEvent(
	t *testing.T,
	ctx context.Context,
	subscription *distributedSubscription,
	expected realtime.WorkspaceEventType,
) {
	t.Helper()

	select {
	case data := <-subscription.publications:
		var fields map[string]json.RawMessage

		if err := json.Unmarshal(
			data,
			&fields,
		); err != nil {
			t.Fatal(err)
		}

		if len(fields) != 1 {
			t.Fatalf(
				"unexpected publication payload: %s",
				data,
			)
		}

		var eventType realtime.WorkspaceEventType

		if err := json.Unmarshal(
			fields["type"],
			&eventType,
		); err != nil {
			t.Fatal(err)
		}

		if eventType != expected {
			t.Fatalf(
				"expected %s, got %s",
				expected,
				eventType,
			)
		}

	case err := <-subscription.errors:
		t.Fatalf(
			"subscription failed: %v",
			err,
		)

	case event := <-subscription.unsubscribed:
		t.Fatalf(
			"subscription unexpectedly ended: %d",
			event.Code,
		)

	case <-ctx.Done():
		t.Fatalf(
			"%s publication timed out",
			expected,
		)
	}
}
