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

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type projectUpdateTestPublisher struct {
	calls     int
	onPublish func(uuid.UUID, realtime.WorkspaceEventType) error
}

func (p *projectUpdateTestPublisher) PublishWorkspaceEvent(
	workspaceID uuid.UUID,
	eventType realtime.WorkspaceEventType,
) error {
	p.calls++

	if p.onPublish != nil {
		return p.onPublish(workspaceID, eventType)
	}

	return nil
}

func TestProjectUpdateRPC(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("RPC integration tests require swellfin_test")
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
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	owner := createRPCUser(t, ctx, client, passwordHash)
	viewer := createRPCUser(t, ctx, client, passwordHash)
	foreignOwner := createRPCUser(t, ctx, client, passwordHash)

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
		viewer.ID,
		workspace.ID,
		workspacemembership.RoleViewer,
	)

	createRPCMembership(
		t,
		ctx,
		client,
		foreignOwner.ID,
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

	publisher := &projectUpdateTestPublisher{}

	router.publisher = publisher

	ownerCtx := createRPCSession(
		t,
		ctx,
		sessions,
		owner.ID,
	)

	viewerCtx := createRPCSession(
		t,
		ctx,
		sessions,
		viewer.ID,
	)

	created, err := projectService.Create(
		ctx,
		owner.ID,
		workspace.ID,
		projects.CreateInput{
			Name:        "Original Project",
			Slug:        "original-project",
			Description: "Original description",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	projectID, err := uuid.Parse(created.ID)
	if err != nil {
		t.Fatal(err)
	}

	_, err = projectService.Create(
		ctx,
		owner.ID,
		workspace.ID,
		projects.CreateInput{
			Name: "Existing Project",
			Slug: "existing-project",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	foreign, err := projectService.Create(
		ctx,
		foreignOwner.ID,
		foreignWorkspace.ID,
		projects.CreateInput{
			Name: "Foreign Project",
			Slug: "foreign-project",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	foreignID, err := uuid.Parse(foreign.ID)
	if err != nil {
		t.Fatal(err)
	}

	input := projects.UpdateInput{
		Name:        "Updated Project",
		Slug:        "updated-project",
		Description: "Updated description",
	}

	updateData := projectUpdateRequestData(
		t,
		workspace.ID,
		projectID,
		input,
	)

	t.Run("publishes only after project and audit event are committed", func(t *testing.T) {
		publisher.onPublish = func(
			workspaceID uuid.UUID,
			eventType realtime.WorkspaceEventType,
		) error {
			if workspaceID != workspace.ID {
				t.Errorf(
					"unexpected workspace: %s",
					workspaceID,
				)
			}

			if eventType != realtime.EventProjectUpdated {
				t.Errorf(
					"unexpected event type: %s",
					eventType,
				)
			}

			record, err := observer.Client.Project.Get(
				ctx,
				projectID,
			)
			if err != nil {
				t.Fatal(err)
			}

			if record.Name != input.Name ||
				record.Slug != input.Slug ||
				record.Description != input.Description {

				t.Error("updated metadata was not committed before publication")
			}

			event, err := observer.Client.AuditEvent.
				Query().
				Where(
					auditevent.ResourceIDEQ(projectID),
					auditevent.ActionEQ(
						string(audit.ActionProjectUpdated),
					),
				).
				Only(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if event.RequestID == nil ||
				*event.RequestID == uuid.Nil ||
				event.ActorID == nil ||
				*event.ActorID != owner.ID ||
				event.Outcome != auditevent.OutcomeSuccess {

				t.Errorf("unexpected audit event: %+v", event)
			}

			return nil
		}

		reply, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.update",
				Data:   updateData,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		expected := projects.Summary{
			ID:          created.ID,
			WorkspaceID: created.WorkspaceID,
			Name:        input.Name,
			Slug:        input.Slug,
			Description: input.Description,
		}

		requireProjectGetReply(
			t,
			reply.Data,
			expected,
		)

		if publisher.calls != 1 {
			t.Fatalf(
				"expected one publication, got %d",
				publisher.calls,
			)
		}

		publisher.onPublish = nil
	})

	t.Run("does not publish unchanged metadata", func(t *testing.T) {
		_, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.update",
				Data:   updateData,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if publisher.calls != 1 {
			t.Error("unchanged metadata triggered publication")
		}

		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			1,
		)
	})

	t.Run("rejects unauthorized and invalid updates", func(t *testing.T) {
		tests := []struct {
			name   string
			ctx    context.Context
			userID uuid.UUID
			data   []byte
			want   error
		}{
			{
				name:   "viewer cannot update",
				ctx:    viewerCtx,
				userID: viewer.ID,
				data:   updateData,
				want:   centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "missing session",
				ctx:    ctx,
				userID: owner.ID,
				data:   updateData,
				want:   centrifuge.ErrorUnauthorized,
			},
			{
				name:   "mismatched session identity",
				ctx:    ownerCtx,
				userID: viewer.ID,
				data:   updateData,
				want:   centrifuge.ErrorUnauthorized,
			},
			{
				name:   "foreign workspace",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectUpdateRequestData(
					t,
					foreignWorkspace.ID,
					foreignID,
					input,
				),
				want: centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "foreign project ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectUpdateRequestData(
					t,
					workspace.ID,
					foreignID,
					input,
				),
				want: errProjectNotFound,
			},
			{
				name:   "missing project",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectUpdateRequestData(
					t,
					workspace.ID,
					uuid.New(),
					input,
				),
				want: errProjectNotFound,
			},
			{
				name:   "invalid slug",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectUpdateRequestData(
					t,
					workspace.ID,
					projectID,
					projects.UpdateInput{
						Name: "Invalid Project",
						Slug: "invalid slug",
					},
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "duplicate slug",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectUpdateRequestData(
					t,
					workspace.ID,
					projectID,
					projects.UpdateInput{
						Name: "Duplicate Project",
						Slug: "existing-project",
					},
				),
				want: errProjectConflict,
			},
			{
				name:   "missing project ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectUpdateRequestData(
					t,
					workspace.ID,
					uuid.Nil,
					input,
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "missing description field",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: []byte(
					`{"workspaceId":"` + workspace.ID.String() +
						`","projectId":"` + projectID.String() +
						`","name":"Updated","slug":"updated"}`,
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "null description",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: []byte(
					`{"workspaceId":"` + workspace.ID.String() +
						`","projectId":"` + projectID.String() +
						`","name":"Updated","slug":"updated","description":null}`,
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "client supplied actor",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: []byte(
					`{"workspaceId":"` + workspace.ID.String() +
						`","projectId":"` + projectID.String() +
						`","name":"Updated","slug":"updated","description":"","userId":"` +
						viewer.ID.String() + `"}`,
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "malformed JSON",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   []byte(`{"name":`),
				want:   centrifuge.ErrorBadRequest,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				reply, err := router.handleRPC(
					test.ctx,
					test.userID.String(),
					centrifuge.RPCEvent{
						Method: "project.update",
						Data:   test.data,
					},
				)

				if !errors.Is(err, test.want) {
					t.Fatalf(
						"expected %v, got %v",
						test.want,
						err,
					)
				}

				if len(reply.Data) != 0 {
					t.Error("failed update returned project data")
				}
			})
		}

		if publisher.calls != 1 {
			t.Error("failed update triggered publication")
		}

		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			1,
		)
	})

	t.Run("preserves committed update when publication fails", func(t *testing.T) {
		publisher.onPublish = func(
			_ uuid.UUID,
			_ realtime.WorkspaceEventType,
		) error {
			return errors.New("broker unavailable")
		}

		reply, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.update",
				Data: projectUpdateRequestData(
					t,
					workspace.ID,
					projectID,
					projects.UpdateInput{
						Name:        "Committed Project",
						Slug:        "committed-project",
						Description: "",
					},
				),
			},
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
				Name:        "Committed Project",
				Slug:        "committed-project",
				Description: "",
			},
		)

		record, err := observer.Client.Project.Get(
			ctx,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if record.Slug != "committed-project" {
			t.Error("publication failure rolled back committed update")
		}

		if publisher.calls != 2 {
			t.Errorf(
				"expected two publication attempts, got %d",
				publisher.calls,
			)
		}

		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			2,
		)

		publisher.onPublish = nil
	})

	t.Run("does not publish when audit persistence fails", func(t *testing.T) {
		expectedErr := errors.New("audit persistence failed")

		client.AuditEvent.Use(
			func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(
					func(
						ctx context.Context,
						mutation ent.Mutation,
					) (ent.Value, error) {
						event, ok := mutation.(*ent.AuditEventMutation)

						if ok && event.Op() == ent.OpCreate {
							id, exists := event.WorkspaceID()

							if exists && id == workspace.ID {
								return nil, expectedErr
							}
						}

						return next.Mutate(ctx, mutation)
					},
				)
			},
		)

		reply, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.update",
				Data: projectUpdateRequestData(
					t,
					workspace.ID,
					projectID,
					projects.UpdateInput{
						Name: "Rollback Project",
						Slug: "rollback-project",
					},
				),
			},
		)

		if !errors.Is(err, centrifuge.ErrorInternal) {
			t.Fatalf(
				"expected internal error, got %v",
				err,
			)
		}

		if len(reply.Data) != 0 {
			t.Error("failed update returned data")
		}

		record, err := observer.Client.Project.Get(
			ctx,
			projectID,
		)
		if err != nil {
			t.Fatal(err)
		}

		if record.Name != "Committed Project" ||
			record.Slug != "committed-project" ||
			record.Description != "" {

			t.Error("project update was not rolled back")
		}

		if publisher.calls != 2 {
			t.Error("rolled back update triggered publication")
		}

		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			2,
		)
	})
}

func projectUpdateRequestData(
	t *testing.T,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	input projects.UpdateInput,
) []byte {
	t.Helper()

	data, err := json.Marshal(struct {
		WorkspaceID uuid.UUID `json:"workspaceId"`
		ProjectID   uuid.UUID `json:"projectId"`
		projects.UpdateInput
	}{
		WorkspaceID: workspaceID,
		ProjectID:   projectID,
		UpdateInput: input,
	})
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func requireRPCProjectUpdateAuditCount(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	projectID uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(projectID),
			auditevent.ActionEQ(
				string(audit.ActionProjectUpdated),
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Errorf(
			"expected %d update audit events, got %d",
			expected,
			count,
		)
	}
}
