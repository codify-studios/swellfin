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
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestDistributedTargetEvents(t *testing.T) {
	databaseURL, valkeyURL := distributedTestURLs(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	nodeA := newDistributedTestNode(t, ctx, databaseURL, valkeyURL)
	nodeB := newDistributedTestNode(t, ctx, databaseURL, valkeyURL)

	passwordHash, err := security.HashPassword("integration-test-password")
	if err != nil {
		t.Fatal(err)
	}

	owner := createRPCUser(t, ctx, nodeA.client, passwordHash)
	admin := createRPCUser(t, ctx, nodeA.client, passwordHash)
	viewer := createRPCUser(t, ctx, nodeA.client, passwordHash)
	foreignOwner := createRPCUser(t, ctx, nodeA.client, passwordHash)

	workspace := createRPCWorkspace(t, ctx, nodeA.client)
	foreignWorkspace := createRPCWorkspace(t, ctx, nodeA.client)
	registerRPCTargetCleanup(t, nodeA.client, workspace.ID, foreignWorkspace.ID)

	createRPCMembership(t, ctx, nodeA.client, owner.ID, workspace.ID, workspacemembership.RoleOwner)
	createRPCMembership(t, ctx, nodeA.client, admin.ID, workspace.ID, workspacemembership.RoleAdmin)
	createRPCMembership(t, ctx, nodeA.client, viewer.ID, workspace.ID, workspacemembership.RoleViewer)
	createRPCMembership(t, ctx, nodeA.client, viewer.ID, foreignWorkspace.ID, workspacemembership.RoleViewer)
	createRPCMembership(t, ctx, nodeA.client, foreignOwner.ID, foreignWorkspace.ID, workspacemembership.RoleOwner)

	ownerToken := createDistributedSession(t, ctx, nodeA.sessions, owner.ID)
	adminToken := createDistributedSession(t, ctx, nodeB.sessions, admin.ID)
	viewerToken := createDistributedSession(t, ctx, nodeB.sessions, viewer.ID)
	foreignToken := createDistributedSession(t, ctx, nodeB.sessions, foreignOwner.ID)

	ownerClient := connectWebSocketTestClient(t, ctx, nodeA.endpoint, nodeA.sessions.Cookie.Name, ownerToken)
	adminClient := connectWebSocketTestClient(t, ctx, nodeB.endpoint, nodeB.sessions.Cookie.Name, adminToken)
	viewerClient := connectWebSocketTestClient(t, ctx, nodeB.endpoint, nodeB.sessions.Cookie.Name, viewerToken)
	foreignClient := connectWebSocketTestClient(t, ctx, nodeB.endpoint, nodeB.sessions.Cookie.Name, foreignToken)

	project := createDistributedProject(t, ctx, ownerClient, workspace.ID, "target-events")
	projectID := rpcLifecycleProjectID(t, project)

	call := func(client *centrifugeclient.Client, method string, data []byte) []byte {
		t.Helper()
		reply, err := client.RPC(ctx, method, data)
		if err != nil {
			t.Fatalf("%s failed: %v", method, err)
		}
		return reply.Data
	}

	env := requireRPCEnvironmentReply(t, call(ownerClient, "environment.create",
		rpcEnvironmentData(t, workspace.ID, projectID, uuid.Nil, map[string]any{
			"name": "Development", "slug": "development", "description": "",
		})), workspace.ID, projectID)
	environmentID := uuid.MustParse(env.ID)

	foreign := requireRPCTargetReply(t, call(foreignClient, "target.create",
		rpcTargetData(t, foreignWorkspace.ID, uuid.Nil, map[string]any{
			"name": "Foreign Podman", "slug": "foreign", "description": "", "provider": "podman",
		})), foreignWorkspace.ID)
	foreignID := uuid.MustParse(foreign.ID)

	// Subscribe only after setup to ensure setup events cannot be confused
	// with the target lifecycle publications.
	eventsA := newDistributedSubscription(t, ownerClient, workspace.ID)
	eventsB := newDistributedSubscription(t, viewerClient, workspace.ID)
	foreignEvents := newDistributedSubscription(t, foreignClient, foreignWorkspace.ID)
	eventsA.requireSubscribed(t, ctx)
	eventsB.requireSubscribed(t, ctx)
	foreignEvents.requireSubscribed(t, ctx)

	rejected := newDistributedSubscription(t, foreignClient, workspace.ID)
	rejected.requirePermissionDenied(t, ctx)

	requireEvents := func(eventType realtime.WorkspaceEventType) {
		t.Helper()
		// The shared helper also asserts that the JSON payload contains
		// only the event type, without resource IDs or configuration.
		requireDistributedLifecycleEvent(t, ctx, eventsA, eventType)
		requireDistributedLifecycleEvent(t, ctx, eventsB, eventType)
		foreignEvents.requireNoPublication(t, ctx)
	}
	requireNoEvents := func() {
		t.Helper()
		eventsA.requireNoPublication(t, ctx)
		eventsB.requireNoPublication(t, ctx)
		foreignEvents.requireNoPublication(t, ctx)
	}

	var targetID uuid.UUID

	targetRequest := func(fields map[string]any) []byte {
		t.Helper()
		return rpcTargetData(t, workspace.ID, targetID, fields)
	}

	bindingRequest := func(fields map[string]any) []byte {
		t.Helper()
		return rpcEnvironmentData(t, workspace.ID, projectID, environmentID, fields)
	}

	requireViewerState := func(slug string, archived bool, binding *uuid.UUID) {
		t.Helper()
		target := requireRPCTargetReply(t, call(viewerClient, "target.get", targetRequest(nil)), workspace.ID)
		if target.ID != targetID.String() || target.Slug != slug || target.Provider != targets.ProviderDocker ||
			(target.ArchivedAt != nil) != archived {
			t.Fatalf("unexpected viewer target state: %+v", target)
		}

		for _, filter := range []bool{false, true} {
			var expected []string
			if filter == archived {
				expected = []string{slug}
			}
			requireRPCTargetList(t, call(viewerClient, "target.list",
				rpcTargetData(t, workspace.ID, uuid.Nil, map[string]any{"archived": filter})),
				workspace.ID, filter, expected...)
		}

		env := requireRPCEnvironmentReply(t, call(viewerClient, "environment.get", bindingRequest(nil)), workspace.ID, projectID)
		if env.ID != environmentID.String() {
			t.Fatal("viewer received another environment")
		}
		requireRPCTargetBinding(t, env, binding)

		// Read the same authoritative state from node A as well.
		other := requireRPCTargetReply(t, call(ownerClient, "target.get", targetRequest(nil)), workspace.ID)
		if other.ID != target.ID || other.Slug != target.Slug || (other.ArchivedAt != nil) != archived {
			t.Fatal("nodes disagree on target state")
		}
	}

	t.Log("reading provider catalog over WebSocket")
	var catalog targets.ProvidersResponse
	if err := json.Unmarshal(call(viewerClient, "target.providers", rpcTargetData(t, workspace.ID, uuid.Nil, nil)), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Providers) != 2 || catalog.Providers[0].ID != targets.ProviderDocker || catalog.Providers[1].ID != targets.ProviderPodman {
		t.Fatal("unexpected provider catalog")
	}

	t.Log("creating target on node A")
	created := requireRPCTargetReply(t, call(ownerClient, "target.create", targetRequest(map[string]any{
		"name": "Docker", "slug": "docker", "description": "First target", "provider": "docker",
	})), workspace.ID)
	targetID = uuid.MustParse(created.ID)
	requireEvents(realtime.EventTargetCreated)
	requireViewerState("docker", false, nil)
	requireRPCTargetAudit(t, ctx, nodeB.client, targetID, workspace.ID, owner.ID, audit.ActionTargetCreated)

	t.Log("rejecting foreign targets and unauthorized mutations")
	_, err = foreignClient.RPC(ctx, "target.get", targetRequest(nil))
	requireWebSocketErrorCode(t, err, centrifuge.ErrorPermissionDenied.Code)
	_, err = viewerClient.RPC(ctx, "target.get", rpcTargetData(t, foreignWorkspace.ID, targetID, nil))
	requireWebSocketErrorCode(t, err, errTargetNotFound.Code)
	_, err = viewerClient.RPC(ctx, "target.get", rpcTargetData(t, workspace.ID, foreignID, nil))
	requireWebSocketErrorCode(t, err, errTargetNotFound.Code)
	_, err = viewerClient.RPC(ctx, "target.archive", targetRequest(nil))
	requireWebSocketErrorCode(t, err, centrifuge.ErrorPermissionDenied.Code)
	_, err = ownerClient.RPC(ctx, "environment.bindTarget", bindingRequest(map[string]any{"targetId": foreignID}))
	requireWebSocketErrorCode(t, err, errEnvironmentNotFound.Code)
	requireNoEvents()

	t.Log("updating target on node B")
	update := map[string]any{"name": "Production Docker", "slug": "production", "description": "Updated on node B"}
	updated := requireRPCTargetReply(t, call(adminClient, "target.update", targetRequest(update)), workspace.ID)
	if updated.ID != created.ID || updated.Name != "Production Docker" || updated.Description != "Updated on node B" {
		t.Fatal("unexpected update response")
	}
	requireEvents(realtime.EventTargetUpdated)
	requireViewerState("production", false, nil)
	requireRPCTargetAudit(t, ctx, nodeA.client, targetID, workspace.ID, admin.ID, audit.ActionTargetUpdated)

	t.Log("binding environment on node A")
	bind := map[string]any{"targetId": targetID}
	bound := requireRPCEnvironmentReply(t, call(ownerClient, "environment.bindTarget", bindingRequest(bind)), workspace.ID, projectID)
	requireRPCTargetBinding(t, bound, &targetID)
	requireEvents(realtime.EventEnvironmentTargetBound)
	requireViewerState("production", false, &targetID)
	requireRPCEnvironmentAudit(t, ctx, nodeB.client, environmentID, workspace.ID, owner.ID, audit.ActionEnvironmentTargetBound)

	t.Log("ensuring unchanged requests and conflicting mutations publish nothing")
	call(adminClient, "target.update", targetRequest(update))
	call(ownerClient, "environment.bindTarget", bindingRequest(bind))
	_, err = adminClient.RPC(ctx, "target.archive", targetRequest(nil))
	requireWebSocketErrorCode(t, err, errTargetConflict.Code)
	_, err = viewerClient.RPC(ctx, "environment.unbindTarget", bindingRequest(nil))
	requireWebSocketErrorCode(t, err, centrifuge.ErrorPermissionDenied.Code)
	requireNoEvents()
	requireViewerState("production", false, &targetID)

	t.Log("unbinding environment on node B")
	unbound := requireRPCEnvironmentReply(t, call(adminClient, "environment.unbindTarget", bindingRequest(nil)), workspace.ID, projectID)
	requireRPCTargetBinding(t, unbound, nil)
	requireEvents(realtime.EventEnvironmentTargetUnbound)
	requireViewerState("production", false, nil)
	requireRPCEnvironmentAudit(t, ctx, nodeA.client, environmentID, workspace.ID, admin.ID, audit.ActionEnvironmentTargetUnbound)

	t.Log("archiving target on node A")
	archived := requireRPCTargetReply(t, call(ownerClient, "target.archive", targetRequest(nil)), workspace.ID)
	if archived.ArchivedAt == nil {
		t.Fatal("archive response has no timestamp")
	}
	requireEvents(realtime.EventTargetArchived)
	requireViewerState("production", true, nil)
	requireRPCTargetAudit(t, ctx, nodeB.client, targetID, workspace.ID, owner.ID, audit.ActionTargetArchived)

	t.Log("rejecting archived target bindings")
	_, err = adminClient.RPC(ctx, "environment.bindTarget", bindingRequest(bind))
	requireWebSocketErrorCode(t, err, errEnvironmentConflict.Code)
	_, err = adminClient.RPC(ctx, "target.update", targetRequest(update))
	requireWebSocketErrorCode(t, err, errTargetConflict.Code)
	call(ownerClient, "target.archive", targetRequest(nil))
	call(adminClient, "environment.unbindTarget", bindingRequest(nil))
	requireNoEvents()

	t.Log("restoring target on node B")
	restored := requireRPCTargetReply(t, call(adminClient, "target.restore", targetRequest(nil)), workspace.ID)
	if restored.ArchivedAt != nil {
		t.Fatal("restore response remains archived")
	}
	requireEvents(realtime.EventTargetRestored)
	requireViewerState("production", false, nil)
	requireRPCTargetAudit(t, ctx, nodeA.client, targetID, workspace.ID, admin.ID, audit.ActionTargetRestored)

	call(adminClient, "target.restore", targetRequest(nil))
	requireNoEvents()

	// Verify final state and reject accidental extra audit writes caused by
	// no-ops, failed operations or read requests.
	requireRPCEnvironmentAuditCount(t, ctx, nodeA.client, environmentID, 3)
	requireRPCTargetAuditCount(t, ctx, nodeB.client, targetID, 4)
}
