package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/centrifugal/centrifuge"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type publishedWorkspaceEvent struct {
	WorkspaceID uuid.UUID
	Type        realtime.WorkspaceEventType
}

type recordingWorkspacePublisher struct {
	events    []publishedWorkspaceEvent
	err       error
	onPublish func()
}

func (p *recordingWorkspacePublisher) PublishWorkspaceEvent(
	workspaceID uuid.UUID,
	eventType realtime.WorkspaceEventType,
) error {
	p.events = append(
		p.events,
		publishedWorkspaceEvent{
			WorkspaceID: workspaceID,
			Type:        eventType,
		},
	)

	if p.onPublish != nil {
		p.onPublish()
	}

	return p.err
}

func TestRealtimeRPC(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("realtime integration tests require swellfin_test")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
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

	client := store.Client

	passwordHash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	owner := createRPCUser(t, ctx, client, passwordHash)
	admin := createRPCUser(t, ctx, client, passwordHash)
	member := createRPCUser(t, ctx, client, passwordHash)
	viewer := createRPCUser(t, ctx, client, passwordHash)
	outsider := createRPCUser(t, ctx, client, passwordHash)

	workspace := createRPCWorkspace(t, ctx, client)
	foreignWorkspace := createRPCWorkspace(t, ctx, client)

	createRPCMembership(
		t,
		ctx,
		client,
		owner.ID,
		workspace.ID,
		workspacemembership.RoleOwner,
	)

	createRPCMembership(
		t,
		ctx,
		client,
		admin.ID,
		workspace.ID,
		workspacemembership.RoleAdmin,
	)

	createRPCMembership(
		t,
		ctx,
		client,
		member.ID,
		workspace.ID,
		workspacemembership.RoleMember,
	)

	createRPCMembership(
		t,
		ctx,
		client,
		viewer.ID,
		workspace.ID,
		workspacemembership.RoleViewer,
	)

	createRPCMembership(
		t,
		ctx,
		client,
		outsider.ID,
		foreignWorkspace.ID,
		workspacemembership.RoleOwner,
	)

	authService, err := auth.NewService(client)
	if err != nil {
		t.Fatal(err)
	}

	workspaceService := workspaces.NewService(client)

	projectService := projects.NewService(
		client,
		workspaceService,
	)

	sessions := scs.New()

	router := NewRouter(
		authService,
		sessions,
		workspaceService,
		projectService,
		environments.NewService(client, workspaceService),
		targets.NewService(client, workspaceService),
	)

	publisher := &recordingWorkspacePublisher{}

	router.publisher = publisher

	ownerCtx := createRPCSession(
		t, ctx, sessions, owner.ID,
	)

	adminCtx := createRPCSession(
		t, ctx, sessions, admin.ID,
	)

	memberCtx := createRPCSession(
		t, ctx, sessions, member.ID,
	)

	viewerCtx := createRPCSession(
		t, ctx, sessions, viewer.ID,
	)

	outsiderCtx := createRPCSession(
		t, ctx, sessions, outsider.ID,
	)

	channel := realtime.WorkspaceChannel(workspace.ID)

	foreignChannel := realtime.WorkspaceChannel(
		foreignWorkspace.ID,
	)

	t.Run("authorizes workspace subscriptions", func(t *testing.T) {
		tests := []struct {
			name    string
			ctx     context.Context
			userID  uuid.UUID
			channel string
			want    error
		}{
			{
				name:    "owner",
				ctx:     ownerCtx,
				userID:  owner.ID,
				channel: channel,
			},
			{
				name:    "admin",
				ctx:     adminCtx,
				userID:  admin.ID,
				channel: channel,
			},
			{
				name:    "member",
				ctx:     memberCtx,
				userID:  member.ID,
				channel: channel,
			},
			{
				name:    "viewer",
				ctx:     viewerCtx,
				userID:  viewer.ID,
				channel: channel,
			},
			{
				name:    "outsider",
				ctx:     outsiderCtx,
				userID:  outsider.ID,
				channel: channel,
				want:    centrifuge.ErrorPermissionDenied,
			},
			{
				name:    "foreign workspace",
				ctx:     ownerCtx,
				userID:  owner.ID,
				channel: foreignChannel,
				want:    centrifuge.ErrorPermissionDenied,
			},
			{
				name:    "missing session",
				ctx:     ctx,
				userID:  owner.ID,
				channel: channel,
				want:    centrifuge.ErrorUnauthorized,
			},
			{
				name:    "mismatched identity",
				ctx:     ownerCtx,
				userID:  viewer.ID,
				channel: channel,
				want:    centrifuge.ErrorUnauthorized,
			},
			{
				name:    "wildcard channel",
				ctx:     ownerCtx,
				userID:  owner.ID,
				channel: "workspace:*",
				want:    centrifuge.ErrorPermissionDenied,
			},
			{
				name:    "unknown channel type",
				ctx:     ownerCtx,
				userID:  owner.ID,
				channel: "project:" + workspace.ID.String(),
				want:    centrifuge.ErrorPermissionDenied,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := router.authorizeWorkspaceSubscription(
					tt.ctx,
					tt.userID.String(),
					tt.channel,
				)

				if !errors.Is(err, tt.want) {
					t.Errorf(
						"expected %v, got %v",
						tt.want,
						err,
					)
				}
			})
		}
	})

	t.Run("publishes event after commit", func(t *testing.T) {
		publisher.onPublish = func() {
			record, err := client.Project.Query().
				Where(
					project.WorkspaceIDEQ(workspace.ID),
					project.SlugEQ("realtime-project"),
				).
				Only(ctx)
			if err != nil {
				t.Fatalf(
					"project not committed before publication: %v",
					err,
				)
			}

			exists, err := client.AuditEvent.Query().
				Where(
					auditevent.WorkspaceIDEQ(workspace.ID),
					auditevent.ResourceIDEQ(record.ID),
					auditevent.ActionEQ("project.created"),
					auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
				).
				Exist(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if !exists {
				t.Fatal("audit event not committed before publication")
			}
		}

		defer func() {
			publisher.onPublish = nil
		}()

		data := realtimeProjectRequest(
			t,
			workspace.ID,
			"realtime-project",
		)

		_, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.create",
				Data:   data,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if len(publisher.events) != 1 {
			t.Fatalf(
				"expected one event, got %d",
				len(publisher.events),
			)
		}

		event := publisher.events[0]

		if event.WorkspaceID != workspace.ID {
			t.Errorf(
				"unexpected workspace: %s",
				event.WorkspaceID,
			)
		}

		if event.Type != realtime.EventProjectCreated {
			t.Errorf(
				"unexpected event type: %s",
				event.Type,
			)
		}
	})

	t.Run("does not publish failed mutations", func(t *testing.T) {
		initialEvents := len(publisher.events)

		data := realtimeProjectRequest(
			t,
			workspace.ID,
			"realtime-project",
		)

		tests := []struct {
			name   string
			ctx    context.Context
			userID uuid.UUID
			want   error
		}{
			{
				name:   "duplicate slug",
				ctx:    ownerCtx,
				userID: owner.ID,
				want:   errProjectConflict,
			},
			{
				name:   "viewer",
				ctx:    viewerCtx,
				userID: viewer.ID,
				want:   centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "outsider",
				ctx:    outsiderCtx,
				userID: outsider.ID,
				want:   centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "unauthenticated",
				ctx:    ctx,
				userID: owner.ID,
				want:   centrifuge.ErrorUnauthorized,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := router.handleRPC(
					tt.ctx,
					tt.userID.String(),
					centrifuge.RPCEvent{
						Method: "project.create",
						Data:   data,
					},
				)

				if !errors.Is(err, tt.want) {
					t.Errorf(
						"expected %v, got %v",
						tt.want,
						err,
					)
				}
			})
		}

		if len(publisher.events) != initialEvents {
			t.Error("failed mutations published additional events")
		}
	})

	t.Run("preserves committed project when publication fails", func(t *testing.T) {
		publisher.err = errors.New("broker unavailable")

		defer func() {
			publisher.err = nil
		}()

		initialEvents := len(publisher.events)

		data := realtimeProjectRequest(
			t,
			workspace.ID,
			"broker-failure-project",
		)

		reply, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.create",
				Data:   data,
			},
		)
		if err != nil {
			t.Fatalf(
				"publication failure changed RPC result: %v",
				err,
			)
		}

		var result projects.Summary

		if err := json.Unmarshal(
			reply.Data,
			&result,
		); err != nil {
			t.Fatal(err)
		}

		projectID, err := uuid.Parse(result.ID)
		if err != nil {
			t.Fatal(err)
		}

		exists, err := client.Project.Query().
			Where(
				project.IDEQ(projectID),
				project.WorkspaceIDEQ(workspace.ID),
			).
			Exist(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if !exists {
			t.Fatal("committed project is missing")
		}

		auditExists, err := client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(workspace.ID),
				auditevent.ResourceIDEQ(projectID),
				auditevent.ActionEQ("project.created"),
				auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
			).
			Exist(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if !auditExists {
			t.Fatal("committed audit event is missing")
		}

		if len(publisher.events) != initialEvents+1 {
			t.Error("expected exactly one publication attempt")
		}
	})

	t.Run("rejects subscriptions after membership revocation", func(t *testing.T) {
		err := router.authorizeWorkspaceSubscription(
			viewerCtx,
			viewer.ID.String(),
			channel,
		)
		if err != nil {
			t.Fatal(err)
		}

		deleted, err := client.WorkspaceMembership.Delete().
			Where(
				workspacemembership.UserIDEQ(viewer.ID),
				workspacemembership.WorkspaceIDEQ(workspace.ID),
			).
			Exec(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if deleted != 1 {
			t.Fatalf(
				"expected one deleted membership, got %d",
				deleted,
			)
		}

		err = router.authorizeWorkspaceSubscription(
			viewerCtx,
			viewer.ID.String(),
			channel,
		)

		if !errors.Is(err, centrifuge.ErrorPermissionDenied) {
			t.Errorf(
				"expected permission denied, got %v",
				err,
			)
		}
	})
}

func realtimeProjectRequest(
	t *testing.T,
	workspaceID uuid.UUID,
	slug string,
) []byte {
	t.Helper()

	data, err := json.Marshal(
		createProjectRequest{
			WorkspaceID: workspaceID,
			CreateInput: projects.CreateInput{
				Name:        "Realtime Test Project",
				Slug:        slug,
				Description: "Realtime integration test",
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return data
}
