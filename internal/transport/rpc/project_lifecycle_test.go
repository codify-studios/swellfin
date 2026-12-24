package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func TestProjectLifecycleRPC(t *testing.T) {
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
	admin := createRPCUser(t, ctx, client, passwordHash)
	member := createRPCUser(t, ctx, client, passwordHash)
	viewer := createRPCUser(t, ctx, client, passwordHash)
	foreignOwner := createRPCUser(t, ctx, client, passwordHash)

	workspace := createRPCWorkspace(t, ctx, client)
	foreignWorkspace := createRPCWorkspace(t, ctx, client)

	memberships := []struct {
		userID uuid.UUID
		role   workspacemembership.Role
	}{
		{owner.ID, workspacemembership.RoleOwner},
		{admin.ID, workspacemembership.RoleAdmin},
		{member.ID, workspacemembership.RoleMember},
		{viewer.ID, workspacemembership.RoleViewer},
	}

	for _, membership := range memberships {
		createRPCMembership(
			t,
			ctx,
			client,
			membership.userID,
			workspace.ID,
			membership.role,
		)
	}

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

	foreignCtx := createRPCSession(
		t, ctx, sessions, foreignOwner.ID,
	)

	createProject := func(
		t *testing.T,
		slug string,
	) projects.Summary {
		t.Helper()

		result, err := projectService.Create(
			ctx,
			owner.ID,
			workspace.ID,
			projects.CreateInput{
				Name:        "Lifecycle Project",
				Slug:        slug,
				Description: "Lifecycle integration test",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		return result
	}

	created := createProject(t, "lifecycle-project")
	projectID := rpcLifecycleProjectID(t, created)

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

	foreignID := rpcLifecycleProjectID(t, foreign)

	input := projectGetRequestData(
		t,
		workspace.ID,
		projectID,
	)

	call := func(
		t *testing.T,
		requestCtx context.Context,
		userID uuid.UUID,
		method string,
		data []byte,
		want error,
	) []byte {
		t.Helper()

		reply, err := router.handleRPC(
			requestCtx,
			userID.String(),
			centrifuge.RPCEvent{
				Method: method,
				Data:   data,
			},
		)

		if !errors.Is(err, want) {
			t.Fatalf(
				"%s: expected %v, got %v",
				method,
				want,
				err,
			)
		}

		if want != nil && len(reply.Data) != 0 {
			t.Fatalf("%s: failed request returned data", method)
		}

		return reply.Data
	}

	requireLists := func(t *testing.T, archived bool) {
		t.Helper()

		active := []projects.Summary{created}
		archivedProjects := []projects.Summary{}

		if archived {
			active = []projects.Summary{}
			archivedProjects = []projects.Summary{created}
		}

		omittedFilter := rpcLifecycleJSON(
			t,
			map[string]any{
				"workspaceId": workspace.ID,
			},
		)

		data := call(
			t,
			viewerCtx,
			viewer.ID,
			"project.list",
			omittedFilter,
			nil,
		)

		requireRPCProjectLifecycleList(
			t,
			data,
			active,
			false,
		)

		data = call(
			t,
			viewerCtx,
			viewer.ID,
			"project.list",
			rpcLifecycleListData(t, workspace.ID, false),
			nil,
		)

		requireRPCProjectLifecycleList(
			t,
			data,
			active,
			false,
		)

		data = call(
			t,
			viewerCtx,
			viewer.ID,
			"project.list",
			rpcLifecycleListData(t, workspace.ID, true),
			nil,
		)

		requireRPCProjectLifecycleList(
			t,
			data,
			archivedProjects,
			true,
		)
	}

	var archivedProject projects.Summary

	t.Run("archives project and publishes only after commit", func(t *testing.T) {
		before := publisher.calls

		publisher.onPublish = func(
			workspaceID uuid.UUID,
			eventType realtime.WorkspaceEventType,
		) error {
			if workspaceID != workspace.ID ||
				eventType != realtime.EventProjectArchived {
				t.Errorf(
					"unexpected publication: %s %s",
					workspaceID,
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

			if record.ArchivedAt == nil {
				t.Fatal("archival was not committed before publication")
			}

			requireRPCProjectLifecycleAudit(
				t,
				ctx,
				observer.Client,
				projectID,
				workspace.ID,
				owner.ID,
				audit.ActionProjectArchived,
			)

			return nil
		}

		defer func() {
			publisher.onPublish = nil
		}()

		data := call(
			t,
			ownerCtx,
			owner.ID,
			"project.archive",
			input,
			nil,
		)

		archivedProject = requireRPCProjectLifecycleReply(
			t,
			data,
			created,
			true,
		)

		if publisher.calls != before+1 {
			t.Fatal("expected exactly one archive publication")
		}

		requireLists(t, true)

		data = call(
			t,
			viewerCtx,
			viewer.ID,
			"project.get",
			input,
			nil,
		)

		requireRPCProjectLifecycleReply(
			t,
			data,
			created,
			true,
		)
	})

	t.Run("repeated archive does not publish", func(t *testing.T) {
		before := publisher.calls

		data := call(
			t,
			adminCtx,
			admin.ID,
			"project.archive",
			input,
			nil,
		)

		result := requireRPCProjectLifecycleReply(
			t,
			data,
			created,
			true,
		)

		if !result.UpdatedAt.Equal(archivedProject.UpdatedAt) ||
			archivedProject.ArchivedAt == nil ||
			!result.ArchivedAt.Equal(*archivedProject.ArchivedAt) {
			t.Fatal("repeated archive changed timestamps")
		}

		if publisher.calls != before {
			t.Fatal("repeated archive triggered publication")
		}

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			1,
		)
	})

	t.Run("rejects unauthorized and malformed lifecycle requests", func(t *testing.T) {
		before := publisher.calls

		tests := []struct {
			name   string
			ctx    context.Context
			userID uuid.UUID
			data   []byte
			want   error
		}{
			{
				name:   "member",
				ctx:    memberCtx,
				userID: member.ID,
				data:   input,
				want:   centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "viewer",
				ctx:    viewerCtx,
				userID: viewer.ID,
				data:   input,
				want:   centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "missing session",
				ctx:    ctx,
				userID: owner.ID,
				data:   input,
				want:   centrifuge.ErrorUnauthorized,
			},
			{
				name:   "mismatched session identity",
				ctx:    viewerCtx,
				userID: owner.ID,
				data:   input,
				want:   centrifuge.ErrorUnauthorized,
			},
			{
				name:   "outsider",
				ctx:    foreignCtx,
				userID: foreignOwner.ID,
				data:   input,
				want:   centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "foreign workspace",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectGetRequestData(
					t,
					foreignWorkspace.ID,
					foreignID,
				),
				want: centrifuge.ErrorPermissionDenied,
			},
			{
				name:   "foreign project ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectGetRequestData(
					t,
					workspace.ID,
					foreignID,
				),
				want: errProjectNotFound,
			},
			{
				name:   "missing project",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectGetRequestData(
					t,
					workspace.ID,
					uuid.New(),
				),
				want: errProjectNotFound,
			},
			{
				name:   "missing project ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId": workspace.ID,
					},
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "missing workspace ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"projectId": projectID,
					},
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "invalid UUID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId": workspace.ID,
						"projectId":   "invalid",
					},
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "client supplied actor",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId": workspace.ID,
						"projectId":   projectID,
						"userId":      owner.ID,
					},
				),
				want: centrifuge.ErrorBadRequest,
			},
			{
				name:   "malformed JSON",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   []byte(`{"projectId":`),
				want:   centrifuge.ErrorBadRequest,
			},
			{
				name:   "null request",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   []byte("null"),
				want:   centrifuge.ErrorBadRequest,
			},
		}

		for _, method := range []string{
			"project.archive",
			"project.restore",
		} {
			t.Run(method, func(t *testing.T) {
				for _, test := range tests {
					t.Run(test.name, func(t *testing.T) {
						call(
							t,
							test.ctx,
							test.userID,
							method,
							test.data,
							test.want,
						)
					})
				}
			})
		}

		if publisher.calls != before {
			t.Fatal("rejected lifecycle request triggered publication")
		}

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			1,
		)

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			observer.Client,
			foreignID,
			0,
		)

		data := call(
			t,
			viewerCtx,
			viewer.ID,
			"project.get",
			input,
			nil,
		)

		requireRPCProjectLifecycleReply(
			t,
			data,
			created,
			true,
		)
	})

	t.Run("rejects invalid archive filters", func(t *testing.T) {
		for _, value := range []string{
			"null",
			`"true"`,
			"1",
			"[]",
			"{}",
		} {
			t.Run(value, func(t *testing.T) {
				data := []byte(fmt.Sprintf(
					`{"workspaceId":"%s","archived":%s}`,
					workspace.ID.String(),
					value,
				))

				call(
					t,
					viewerCtx,
					viewer.ID,
					"project.list",
					data,
					centrifuge.ErrorBadRequest,
				)
			})
		}

		call(
			t,
			foreignCtx,
			foreignOwner.ID,
			"project.list",
			rpcLifecycleListData(t, workspace.ID, true),
			centrifuge.ErrorPermissionDenied,
		)
	})

	t.Run("rejects edits to archived projects", func(t *testing.T) {
		before := publisher.calls

		call(
			t,
			ownerCtx,
			owner.ID,
			"project.update",
			projectUpdateRequestData(
				t,
				workspace.ID,
				projectID,
				projects.UpdateInput{
					Name:        "Forbidden update",
					Slug:        "forbidden-update",
					Description: "",
				},
			),
			errProjectConflict,
		)

		if publisher.calls != before {
			t.Fatal("archived project update triggered publication")
		}

		requireRPCProjectUpdateAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			0,
		)
	})

	t.Run("restores project and publishes only after commit", func(t *testing.T) {
		before := publisher.calls

		publisher.onPublish = func(
			workspaceID uuid.UUID,
			eventType realtime.WorkspaceEventType,
		) error {
			if workspaceID != workspace.ID ||
				eventType != realtime.EventProjectRestored {
				t.Errorf(
					"unexpected publication: %s %s",
					workspaceID,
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

			if record.ArchivedAt != nil {
				t.Fatal("restore was not committed before publication")
			}

			requireRPCProjectLifecycleAudit(
				t,
				ctx,
				observer.Client,
				projectID,
				workspace.ID,
				admin.ID,
				audit.ActionProjectRestored,
			)

			return nil
		}

		defer func() {
			publisher.onPublish = nil
		}()

		data := call(
			t,
			adminCtx,
			admin.ID,
			"project.restore",
			input,
			nil,
		)

		result := requireRPCProjectLifecycleReply(
			t,
			data,
			created,
			false,
		)

		if publisher.calls != before+1 {
			t.Fatal("expected exactly one restore publication")
		}

		requireLists(t, false)

		data = call(
			t,
			ownerCtx,
			owner.ID,
			"project.restore",
			input,
			nil,
		)

		repeated := requireRPCProjectLifecycleReply(
			t,
			data,
			created,
			false,
		)

		if publisher.calls != before+1 ||
			!repeated.UpdatedAt.Equal(result.UpdatedAt) {
			t.Fatal("repeated restore changed state or published")
		}

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			2,
		)
	})

	t.Run("preserves committed lifecycle changes when publication fails", func(t *testing.T) {
		item := createProject(t, "broker-failure")
		id := rpcLifecycleProjectID(t, item)

		data := projectGetRequestData(
			t,
			workspace.ID,
			id,
		)

		before := publisher.calls

		publisher.onPublish = func(
			_ uuid.UUID,
			_ realtime.WorkspaceEventType,
		) error {
			return errors.New("broker unavailable")
		}

		defer func() {
			publisher.onPublish = nil
		}()

		tests := []struct {
			method   string
			archived bool
			action   audit.Action
		}{
			{
				"project.archive",
				true,
				audit.ActionProjectArchived,
			},
			{
				"project.restore",
				false,
				audit.ActionProjectRestored,
			},
		}

		for _, test := range tests {
			t.Run(test.method, func(t *testing.T) {
				reply := call(
					t,
					ownerCtx,
					owner.ID,
					test.method,
					data,
					nil,
				)

				requireRPCProjectLifecycleReply(
					t,
					reply,
					item,
					test.archived,
				)

				record, err := observer.Client.Project.Get(
					ctx,
					id,
				)
				if err != nil {
					t.Fatal(err)
				}

				if (record.ArchivedAt != nil) != test.archived {
					t.Fatal("publication failure rolled back lifecycle change")
				}

				requireRPCProjectLifecycleAudit(
					t,
					ctx,
					observer.Client,
					id,
					workspace.ID,
					owner.ID,
					test.action,
				)
			})
		}

		if publisher.calls != before+2 {
			t.Fatal("expected two publication attempts")
		}

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			observer.Client,
			id,
			2,
		)
	})

	t.Run("does not publish when lifecycle audit persistence fails", func(t *testing.T) {
		tests := []struct {
			name   string
			method string
			action audit.Action
		}{
			{
				"archive",
				"project.archive",
				audit.ActionProjectArchived,
			},
			{
				"restore",
				"project.restore",
				audit.ActionProjectRestored,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				item := createProject(t, "rollback-"+test.name)
				id := rpcLifecycleProjectID(t, item)

				expectedCount := 0

				if test.action == audit.ActionProjectRestored {
					_, err := projectService.Archive(
						ctx,
						owner.ID,
						workspace.ID,
						id,
					)
					if err != nil {
						t.Fatal(err)
					}

					expectedCount = 1
				}

				initial, err := observer.Client.Project.Get(
					ctx,
					id,
				)
				if err != nil {
					t.Fatal(err)
				}

				before := publisher.calls

				client.AuditEvent.Use(
					func(next ent.Mutator) ent.Mutator {
						return ent.MutateFunc(
							func(
								ctx context.Context,
								mutation ent.Mutation,
							) (ent.Value, error) {
								event, ok := mutation.(*ent.AuditEventMutation)

								if ok && event.Op() == ent.OpCreate {
									resourceID, hasResource := event.ResourceID()
									action, hasAction := event.Action()

									if hasResource &&
										resourceID == id &&
										hasAction &&
										action == string(test.action) {
										return nil, errors.New(
											"audit persistence failed",
										)
									}
								}

								return next.Mutate(ctx, mutation)
							},
						)
					},
				)

				call(
					t,
					ownerCtx,
					owner.ID,
					test.method,
					projectGetRequestData(
						t,
						workspace.ID,
						id,
					),
					centrifuge.ErrorInternal,
				)

				current, err := observer.Client.Project.Get(
					ctx,
					id,
				)
				if err != nil {
					t.Fatal(err)
				}

				if (current.ArchivedAt == nil) !=
					(initial.ArchivedAt == nil) {
					t.Fatal("archival state was not rolled back")
				}

				if initial.ArchivedAt != nil &&
					!current.ArchivedAt.Equal(*initial.ArchivedAt) {
					t.Fatal("archival timestamp was not rolled back")
				}

				if !current.UpdatedAt.Equal(initial.UpdatedAt) {
					t.Fatal("modification timestamp was not rolled back")
				}

				if publisher.calls != before {
					t.Fatal("rolled back lifecycle change triggered publication")
				}

				requireRPCProjectLifecycleAuditCount(
					t,
					ctx,
					observer.Client,
					id,
					expectedCount,
				)
			})
		}
	})
}

func rpcLifecycleProjectID(
	t *testing.T,
	item projects.Summary,
) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(item.ID)
	if err != nil || id == uuid.Nil {
		t.Fatalf("invalid project ID: %q", item.ID)
	}

	return id
}

func rpcLifecycleJSON(
	t *testing.T,
	value any,
) []byte {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func rpcLifecycleListData(
	t *testing.T,
	workspaceID uuid.UUID,
	archived bool,
) []byte {
	t.Helper()

	return rpcLifecycleJSON(
		t,
		map[string]any{
			"workspaceId": workspaceID,
			"archived":    archived,
		},
	)
}

func requireRPCProjectLifecycleReply(
	t *testing.T,
	data []byte,
	expected projects.Summary,
	archived bool,
) projects.Summary {
	t.Helper()

	requireProjectGetReply(
		t,
		data,
		expected,
	)

	var fields map[string]json.RawMessage

	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}

	archivedAt, exists := fields["archivedAt"]
	if !exists {
		t.Fatal("response has no archivedAt field")
	}

	var result projects.Summary

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	if (result.ArchivedAt != nil) != archived {
		t.Fatalf(
			"unexpected archivedAt: %s",
			archivedAt,
		)
	}

	if archived {
		if result.ArchivedAt.IsZero() {
			t.Fatal("invalid archival timestamp")
		}
	} else if string(archivedAt) != "null" {
		t.Fatal("active project must return archivedAt as null")
	}

	return result
}

func requireRPCProjectLifecycleList(
	t *testing.T,
	data []byte,
	expected []projects.Summary,
	archived bool,
) {
	t.Helper()

	var response struct {
		Projects []json.RawMessage `json:"projects"`
	}

	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatal(err)
	}

	if response.Projects == nil {
		t.Fatal("project list must be a JSON array")
	}

	if len(response.Projects) != len(expected) {
		t.Fatalf(
			"expected %d projects, got %d",
			len(expected),
			len(response.Projects),
		)
	}

	for i, item := range expected {
		requireRPCProjectLifecycleReply(
			t,
			response.Projects[i],
			item,
			archived,
		)
	}
}

func requireRPCProjectLifecycleAudit(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	projectID uuid.UUID,
	workspaceID uuid.UUID,
	actorID uuid.UUID,
	action audit.Action,
) {
	t.Helper()

	event, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(projectID),
			auditevent.ActionEQ(string(action)),
		).
		Only(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if event.ActorType != auditevent.ActorTypeUser ||
		event.ActorID == nil ||
		*event.ActorID != actorID ||
		event.WorkspaceID == nil ||
		*event.WorkspaceID != workspaceID ||
		event.ResourceID == nil ||
		*event.ResourceID != projectID ||
		event.ResourceType != string(audit.ResourceProject) ||
		event.Action != string(action) ||
		event.Outcome != auditevent.OutcomeSuccess ||
		event.RequestID == nil ||
		*event.RequestID == uuid.Nil {
		t.Fatalf("unexpected lifecycle audit event: %+v", event)
	}
}

func requireRPCProjectLifecycleAuditCount(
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
			auditevent.ActionIn(
				string(audit.ActionProjectArchived),
				string(audit.ActionProjectRestored),
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d lifecycle audit events, got %d",
			expected,
			count,
		)
	}
}
