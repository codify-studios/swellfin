package rpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestDistributedProjectUpdatedEvents(t *testing.T) {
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
		"original-project",
	)

	projectID, err := uuid.Parse(created.ID)
	if err != nil {
		t.Fatal(err)
	}

	workspaceEvents := newDistributedSubscription(
		t,
		viewerClient,
		workspace.ID,
	)

	foreignEvents := newDistributedSubscription(
		t,
		viewerClient,
		foreignWorkspace.ID,
	)

	workspaceEvents.requireSubscribed(t, ctx)
	foreignEvents.requireSubscribed(t, ctx)

	input := projects.UpdateInput{
		Name:        "Updated Distributed Project",
		Slug:        "updated-project",
		Description: "Updated through node A",
	}

	updateData := projectUpdateRequestData(
		t,
		workspace.ID,
		projectID,
		input,
	)

	t.Run("delivers project updated across nodes", func(t *testing.T) {
		reply, err := ownerClient.RPC(
			ctx,
			"project.update",
			updateData,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireProjectGetReply(
			t,
			reply.Data,
			projects.Summary{
				ID:          created.ID,
				WorkspaceID: created.WorkspaceID,
				Name:        input.Name,
				Slug:        input.Slug,
				Description: input.Description,
			},
		)

		requireDistributedProjectUpdatedEvent(
			t,
			ctx,
			workspaceEvents,
		)

		foreignEvents.requireNoPublication(
			t,
			ctx,
		)
	})

	t.Run("viewer reloads updated details on another node", func(t *testing.T) {
		reply, err := viewerClient.RPC(
			ctx,
			"project.get",
			projectGetRequestData(
				t,
				workspace.ID,
				projectID,
			),
		)
		if err != nil {
			t.Fatal(err)
		}

		requireProjectGetReply(
			t,
			reply.Data,
			projects.Summary{
				ID:          created.ID,
				WorkspaceID: created.WorkspaceID,
				Name:        input.Name,
				Slug:        input.Slug,
				Description: input.Description,
			},
		)
	})

	t.Run("viewer reloads updated project list", func(t *testing.T) {
		requireDistributedProjects(
			t,
			ctx,
			viewerClient,
			workspace.ID,
			input.Slug,
		)
	})

	t.Run("unchanged update publishes no event", func(t *testing.T) {
		reply, err := ownerClient.RPC(
			ctx,
			"project.update",
			updateData,
		)
		if err != nil {
			t.Fatal(err)
		}

		requireProjectGetReply(
			t,
			reply.Data,
			projects.Summary{
				ID:          created.ID,
				WorkspaceID: created.WorkspaceID,
				Name:        input.Name,
				Slug:        input.Slug,
				Description: input.Description,
			},
		)

		workspaceEvents.requireNoPublication(
			t,
			ctx,
		)

		foreignEvents.requireNoPublication(
			t,
			ctx,
		)
	})

	t.Run("viewer cannot modify project metadata", func(t *testing.T) {
		_, err := viewerClient.RPC(
			ctx,
			"project.update",
			projectUpdateRequestData(
				t,
				workspace.ID,
				projectID,
				projects.UpdateInput{
					Name:        "Unauthorized Project",
					Slug:        "unauthorized-project",
					Description: "Must not be persisted",
				},
			),
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorPermissionDenied.Code,
		)

		workspaceEvents.requireNoPublication(
			t,
			ctx,
		)

		foreignEvents.requireNoPublication(
			t,
			ctx,
		)

		reply, err := viewerClient.RPC(
			ctx,
			"project.get",
			projectGetRequestData(
				t,
				workspace.ID,
				projectID,
			),
		)
		if err != nil {
			t.Fatal(err)
		}

		requireProjectGetReply(
			t,
			reply.Data,
			projects.Summary{
				ID:          created.ID,
				WorkspaceID: created.WorkspaceID,
				Name:        input.Name,
				Slug:        input.Slug,
				Description: input.Description,
			},
		)
	})

	t.Run("records exactly one successful update audit event", func(t *testing.T) {
		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			nodeB.client,
			projectID,
			1,
		)
	})
}

func requireDistributedProjectUpdatedEvent(
	t *testing.T,
	ctx context.Context,
	subscription *distributedSubscription,
) {
	t.Helper()

	select {
	case data := <-subscription.publications:
		var event realtime.WorkspaceEvent

		if err := json.Unmarshal(
			data,
			&event,
		); err != nil {
			t.Fatal(err)
		}

		if event.Type != realtime.EventProjectUpdated {
			t.Fatalf(
				"expected project.updated, got %s",
				event.Type,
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
		t.Fatal("project.updated publication timed out")
	}
}
