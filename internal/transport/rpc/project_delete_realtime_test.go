package rpc

import (
	"context"
	"testing"
	"time"

	"github.com/centrifugal/centrifuge"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestDistributedProjectDeletionEvents(t *testing.T) {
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
		"deletion-project",
	)

	projectID := rpcLifecycleProjectID(t, created)

	getInput := projectGetRequestData(
		t,
		workspace.ID,
		projectID,
	)

	deleteInput := rpcProjectDeleteData(
		t,
		workspace.ID,
		projectID,
		created.Slug,
	)

	archiveReply, err := ownerClient.RPC(
		ctx,
		"project.archive",
		getInput,
	)
	if err != nil {
		t.Fatal(err)
	}

	archived := requireRPCProjectLifecycleReply(
		t,
		archiveReply.Data,
		created,
		true,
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

	requireViewerArchivedState := func(t *testing.T) {
		t.Helper()

		reply, err := viewerClient.RPC(
			ctx,
			"project.get",
			getInput,
		)
		if err != nil {
			t.Fatal(err)
		}

		result := requireRPCProjectLifecycleReply(
			t,
			reply.Data,
			archived,
			true,
		)

		if archived.ArchivedAt == nil ||
			result.ArchivedAt == nil ||
			!result.ArchivedAt.Equal(*archived.ArchivedAt) ||
			!result.UpdatedAt.Equal(archived.UpdatedAt) {
			t.Fatal("archived project state changed")
		}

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
			[]projects.Summary{archived},
			true,
		)
	}

	t.Run("viewer can retrieve archived project before deletion", func(t *testing.T) {
		requireViewerArchivedState(t)
	})

	t.Run("admin and viewer cannot permanently delete archived projects", func(t *testing.T) {
		_, err := adminClient.RPC(
			ctx,
			"project.delete",
			deleteInput,
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorPermissionDenied.Code,
		)

		_, err = viewerClient.RPC(
			ctx,
			"project.delete",
			deleteInput,
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorPermissionDenied.Code,
		)

		requireNoEvents(t)
		requireViewerArchivedState(t)

		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			nodeB.client,
			projectID,
			0,
		)
	})

	t.Run("invalid slug confirmation does not publish", func(t *testing.T) {
		_, err := ownerClient.RPC(
			ctx,
			"project.delete",
			rpcProjectDeleteData(
				t,
				workspace.ID,
				projectID,
				"incorrect-slug",
			),
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorBadRequest.Code,
		)

		requireNoEvents(t)
		requireViewerArchivedState(t)

		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			nodeB.client,
			projectID,
			0,
		)
	})

	t.Run("delivers project deleted from node A to node B", func(t *testing.T) {
		reply, err := ownerClient.RPC(
			ctx,
			"project.delete",
			deleteInput,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireRPCProjectDeleteReply(
			t,
			reply.Data,
			workspace.ID,
			projectID,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsA,
			realtime.EventProjectDeleted,
		)

		requireDistributedLifecycleEvent(
			t,
			ctx,
			eventsB,
			realtime.EventProjectDeleted,
		)

		foreignEvents.requireNoPublication(t, ctx)

		_, err = nodeB.client.Project.Get(
			ctx,
			projectID,
		)
		if !ent.IsNotFound(err) {
			t.Fatalf(
				"expected committed project deletion on node B, got %v",
				err,
			)
		}

		requireRPCProjectLifecycleAudit(
			t,
			ctx,
			nodeB.client,
			projectID,
			workspace.ID,
			owner.ID,
			audit.ActionProjectDeleted,
		)
	})

	t.Run("viewer observes deleted project on node B", func(t *testing.T) {
		_, err := viewerClient.RPC(
			ctx,
			"project.get",
			getInput,
		)

		requireWebSocketErrorCode(
			t,
			err,
			errProjectNotFound.Code,
		)

		for _, archivedFilter := range []bool{
			false,
			true,
		} {
			reply, err := viewerClient.RPC(
				ctx,
				"project.list",
				rpcLifecycleListData(
					t,
					workspace.ID,
					archivedFilter,
				),
			)
			if err != nil {
				t.Fatal(err)
			}

			requireRPCProjectLifecycleList(
				t,
				reply.Data,
				[]projects.Summary{},
				archivedFilter,
			)
		}
	})

	t.Run("repeated deletion and restoration do not produce events", func(t *testing.T) {
		_, err := ownerClient.RPC(
			ctx,
			"project.delete",
			deleteInput,
		)

		requireWebSocketErrorCode(
			t,
			err,
			errProjectNotFound.Code,
		)

		_, err = adminClient.RPC(
			ctx,
			"project.restore",
			getInput,
		)

		requireWebSocketErrorCode(
			t,
			err,
			errProjectNotFound.Code,
		)

		requireNoEvents(t)
	})

	t.Run("preserves complete project audit history", func(t *testing.T) {
		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			nodeA.client,
			projectID,
			1,
		)

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			nodeB.client,
			projectID,
			1,
		)

		for _, action := range []audit.Action{
			audit.ActionProjectCreated,
			audit.ActionProjectArchived,
			audit.ActionProjectDeleted,
		} {
			requireRPCProjectLifecycleAudit(
				t,
				ctx,
				nodeB.client,
				projectID,
				workspace.ID,
				owner.ID,
				action,
			)
		}

		count, err := nodeB.client.AuditEvent.
			Query().
			Where(
				auditevent.ResourceIDEQ(projectID),
				auditevent.ResourceTypeEQ(
					string(audit.ResourceProject),
				),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if count != 3 {
			t.Fatalf(
				"expected create, archive and delete audit events, got %d",
				count,
			)
		}
	})
}
