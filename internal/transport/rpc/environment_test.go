package rpc

import (
	"bytes"
	"context"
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
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/environment"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestEnvironmentRPC(t *testing.T) {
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
		45*time.Second,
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

	registerRPCEnvironmentCleanup(
		t,
		client,
		workspace.ID,
		foreignWorkspace.ID,
	)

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

	createRPCMembership(
		t,
		ctx,
		client,
		owner.ID,
		foreignWorkspace.ID,
		workspacemembership.RoleViewer,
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

	environmentService := environments.NewService(
		client,
		workspaceService,
	)

	sessions := scs.New()

	router := NewRouter(
		authService,
		sessions,
		workspaceService,
		projectService,
		environmentService,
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
		userID uuid.UUID,
		workspaceID uuid.UUID,
		slug string,
	) uuid.UUID {
		t.Helper()

		result, err := projectService.Create(
			ctx,
			userID,
			workspaceID,
			projects.CreateInput{
				Name: slug,
				Slug: slug,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		return rpcLifecycleProjectID(t, result)
	}

	projectID := createProject(
		owner.ID,
		workspace.ID,
		"environment-project",
	)

	siblingID := createProject(
		owner.ID,
		workspace.ID,
		"sibling-project",
	)

	foreignProjectID := createProject(
		foreignOwner.ID,
		foreignWorkspace.ID,
		"foreign-project",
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
			t.Fatal("failed RPC returned data")
		}

		return reply.Data
	}

	t.Run("commits_mutations_before_publication", func(t *testing.T) {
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

		var environmentID uuid.UUID

		mutate := func(
			method string,
			requestCtx context.Context,
			actorID uuid.UUID,
			input map[string]any,
			eventType realtime.WorkspaceEventType,
			slug string,
			archived bool,
			deleted bool,
		) environments.Summary {
			t.Helper()

			before := publisher.calls

			var observedID uuid.UUID
			var requestID uuid.UUID

			publisher.onPublish = func(
				workspaceID uuid.UUID,
				actualEvent realtime.WorkspaceEventType,
			) error {
				if workspaceID != workspace.ID ||
					actualEvent != eventType {
					t.Fatalf(
						"unexpected publication: %s %s",
						workspaceID,
						actualEvent,
					)
				}

				if deleted {
					observedID = environmentID

					_, err := observer.Client.Environment.Get(
						ctx,
						environmentID,
					)
					if !ent.IsNotFound(err) {
						t.Fatalf(
							"deletion was not committed: %v",
							err,
						)
					}
				} else {
					record, err := observer.Client.Environment.
						Query().
						Where(
							environment.ProjectIDEQ(
								projectID,
							),
							environment.SlugEQ(slug),
						).
						Only(ctx)
					if err != nil {
						t.Fatalf(
							"environment mutation was not committed: %v",
							err,
						)
					}

					observedID = record.ID

					if (record.ArchivedAt != nil) != archived {
						t.Fatal("unexpected committed archival state")
					}

					if environmentID != uuid.Nil &&
						record.ID != environmentID {
						t.Fatal("environment identity changed")
					}
				}

				requestID = requireRPCEnvironmentAudit(
					t,
					ctx,
					observer.Client,
					observedID,
					workspace.ID,
					actorID,
					audit.Action(eventType),
				)

				return nil
			}

			defer func() {
				publisher.onPublish = nil
			}()

			data := call(
				t,
				requestCtx,
				actorID,
				method,
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					environmentID,
					input,
				),
				nil,
			)

			if publisher.calls != before+1 {
				t.Fatal("expected exactly one publication")
			}

			requireRPCEnvironmentLogs(
				t,
				logs.Bytes(),
				requestID,
				method,
				eventType,
				observedID,
			)

			if deleted {
				var result environments.DeleteResult

				if err := json.Unmarshal(
					data,
					&result,
				); err != nil {
					t.Fatal(err)
				}

				if result.WorkspaceID != workspace.ID.String() ||
					result.ProjectID != projectID.String() ||
					result.EnvironmentID != environmentID.String() {
					t.Fatalf(
						"unexpected deletion response: %+v",
						result,
					)
				}

				return environments.Summary{}
			}

			result := requireRPCEnvironmentReply(
				t,
				data,
				workspace.ID,
				projectID,
			)

			if result.ID != observedID.String() ||
				result.Slug != slug ||
				(result.ArchivedAt != nil) != archived {
				t.Fatal("RPC response does not match committed state")
			}

			return result
		}

		created := mutate(
			"environment.create",
			memberCtx,
			member.ID,
			map[string]any{
				"name":        "Development",
				"slug":        "development",
				"description": "Initial description",
			},
			realtime.EventEnvironmentCreated,
			"development",
			false,
			false,
		)

		environmentID = uuid.MustParse(created.ID)

		updateInput := map[string]any{
			"name":        "Production",
			"slug":        "production",
			"description": "Updated description",
		}

		mutate(
			"environment.update",
			memberCtx,
			member.ID,
			updateInput,
			realtime.EventEnvironmentUpdated,
			"production",
			false,
			false,
		)

		before := publisher.calls

		call(
			t,
			memberCtx,
			member.ID,
			"environment.update",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				environmentID,
				updateInput,
			),
			nil,
		)

		if publisher.calls != before {
			t.Fatal("unchanged update triggered publication")
		}

		mutate(
			"environment.archive",
			adminCtx,
			admin.ID,
			nil,
			realtime.EventEnvironmentArchived,
			"production",
			true,
			false,
		)

		before = publisher.calls

		call(
			t,
			adminCtx,
			admin.ID,
			"environment.archive",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				environmentID,
				nil,
			),
			nil,
		)

		if publisher.calls != before {
			t.Fatal("repeated archive triggered publication")
		}

		activeData := call(
			t,
			viewerCtx,
			viewer.ID,
			"environment.list",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				uuid.Nil,
				map[string]any{"archived": false},
			),
			nil,
		)

		requireRPCEnvironmentList(
			t,
			activeData,
			workspace.ID,
			projectID,
			false,
		)

		archivedData := call(
			t,
			viewerCtx,
			viewer.ID,
			"environment.list",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				uuid.Nil,
				map[string]any{"archived": true},
			),
			nil,
		)

		requireRPCEnvironmentList(
			t,
			archivedData,
			workspace.ID,
			projectID,
			true,
			"production",
		)

		mutate(
			"environment.restore",
			adminCtx,
			admin.ID,
			nil,
			realtime.EventEnvironmentRestored,
			"production",
			false,
			false,
		)

		before = publisher.calls

		call(
			t,
			adminCtx,
			admin.ID,
			"environment.restore",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				environmentID,
				nil,
			),
			nil,
		)

		if publisher.calls != before {
			t.Fatal("repeated restore triggered publication")
		}

		mutate(
			"environment.archive",
			ownerCtx,
			owner.ID,
			nil,
			realtime.EventEnvironmentArchived,
			"production",
			true,
			false,
		)

		mutate(
			"environment.delete",
			ownerCtx,
			owner.ID,
			map[string]any{
				"confirmationSlug": "production",
			},
			realtime.EventEnvironmentDeleted,
			"production",
			true,
			true,
		)

		call(
			t,
			viewerCtx,
			viewer.ID,
			"environment.get",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				environmentID,
				nil,
			),
			errEnvironmentNotFound,
		)

		requireRPCEnvironmentAuditCount(
			t,
			ctx,
			observer.Client,
			environmentID,
			6,
		)
	})

	t.Run("enforces_scope_roles_and_request_validation", func(t *testing.T) {
		created, err := environmentService.Create(
			ctx,
			owner.ID,
			workspace.ID,
			projectID,
			environments.CreateInput{
				Name: "Protected",
				Slug: "protected",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		id := uuid.MustParse(created.ID)

		foreign, err := environmentService.Create(
			ctx,
			foreignOwner.ID,
			foreignWorkspace.ID,
			foreignProjectID,
			environments.CreateInput{
				Name: "Foreign",
				Slug: "foreign",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		foreignID := uuid.MustParse(foreign.ID)

		getData := rpcEnvironmentData(
			t,
			workspace.ID,
			projectID,
			id,
			nil,
		)

		createData := rpcEnvironmentData(
			t,
			workspace.ID,
			projectID,
			uuid.Nil,
			map[string]any{
				"name": "Protected",
				"slug": "protected",
			},
		)

		updateData := rpcEnvironmentData(
			t,
			workspace.ID,
			projectID,
			id,
			map[string]any{
				"name":        "Changed",
				"slug":        "changed",
				"description": "",
			},
		)

		deleteData := rpcEnvironmentData(
			t,
			workspace.ID,
			projectID,
			id,
			map[string]any{
				"confirmationSlug": "protected",
			},
		)

		before := publisher.calls

		tests := []struct {
			name       string
			requestCtx context.Context
			userID     uuid.UUID
			method     string
			data       []byte
			want       error
		}{
			{
				"viewer_create",
				viewerCtx,
				viewer.ID,
				"environment.create",
				createData,
				centrifuge.ErrorPermissionDenied,
			},
			{
				"viewer_update",
				viewerCtx,
				viewer.ID,
				"environment.update",
				updateData,
				centrifuge.ErrorPermissionDenied,
			},
			{
				"member_archive",
				memberCtx,
				member.ID,
				"environment.archive",
				getData,
				centrifuge.ErrorPermissionDenied,
			},
			{
				"member_restore",
				memberCtx,
				member.ID,
				"environment.restore",
				getData,
				centrifuge.ErrorPermissionDenied,
			},
			{
				"admin_delete",
				adminCtx,
				admin.ID,
				"environment.delete",
				deleteData,
				centrifuge.ErrorPermissionDenied,
			},
			{
				"active_delete",
				ownerCtx,
				owner.ID,
				"environment.delete",
				deleteData,
				errEnvironmentConflict,
			},
			{
				"duplicate_slug",
				ownerCtx,
				owner.ID,
				"environment.create",
				createData,
				errEnvironmentConflict,
			},
			{
				"outsider",
				foreignCtx,
				foreignOwner.ID,
				"environment.get",
				getData,
				centrifuge.ErrorPermissionDenied,
			},
			{
				"missing_session",
				ctx,
				owner.ID,
				"environment.get",
				getData,
				centrifuge.ErrorUnauthorized,
			},
			{
				"mismatched_identity",
				ownerCtx,
				viewer.ID,
				"environment.get",
				getData,
				centrifuge.ErrorUnauthorized,
			},
			{
				"sibling_project_mismatch",
				ownerCtx,
				owner.ID,
				"environment.get",
				rpcEnvironmentData(
					t,
					workspace.ID,
					siblingID,
					id,
					nil,
				),
				errEnvironmentNotFound,
			},
			{
				"foreign_environment",
				ownerCtx,
				owner.ID,
				"environment.get",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					foreignID,
					nil,
				),
				errEnvironmentNotFound,
			},
			{
				"foreign_project_in_authorized_workspace",
				ownerCtx,
				owner.ID,
				"environment.get",
				rpcEnvironmentData(
					t,
					workspace.ID,
					foreignProjectID,
					foreignID,
					nil,
				),
				errEnvironmentNotFound,
			},
			{
				"missing_project",
				ownerCtx,
				owner.ID,
				"environment.get",
				rpcEnvironmentData(
					t,
					workspace.ID,
					uuid.New(),
					id,
					nil,
				),
				errEnvironmentNotFound,
			},
			{
				"missing_environment",
				ownerCtx,
				owner.ID,
				"environment.get",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.New(),
					nil,
				),
				errEnvironmentNotFound,
			},
			{
				"missing_project_id",
				ownerCtx,
				owner.ID,
				"environment.list",
				rpcEnvironmentData(
					t,
					workspace.ID,
					uuid.Nil,
					uuid.Nil,
					nil,
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"missing_environment_id",
				ownerCtx,
				owner.ID,
				"environment.get",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.Nil,
					nil,
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"invalid_archived_filter",
				ownerCtx,
				owner.ID,
				"environment.list",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.Nil,
					map[string]any{"archived": "true"},
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"null_archived_filter",
				ownerCtx,
				owner.ID,
				"environment.list",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.Nil,
					map[string]any{"archived": nil},
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"client_supplied_actor",
				ownerCtx,
				owner.ID,
				"environment.create",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.Nil,
					map[string]any{
						"name":   "Forged",
						"slug":   "forged",
						"userId": owner.ID,
					},
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"client_supplied_role",
				ownerCtx,
				owner.ID,
				"environment.create",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					uuid.Nil,
					map[string]any{
						"name": "Forged",
						"slug": "forged",
						"role": "owner",
					},
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"missing_update_description",
				ownerCtx,
				owner.ID,
				"environment.update",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					id,
					map[string]any{
						"name": "Changed",
						"slug": "changed",
					},
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"null_delete_confirmation",
				ownerCtx,
				owner.ID,
				"environment.delete",
				rpcEnvironmentData(
					t,
					workspace.ID,
					projectID,
					id,
					map[string]any{
						"confirmationSlug": nil,
					},
				),
				centrifuge.ErrorBadRequest,
			},
			{
				"malformed_json",
				ownerCtx,
				owner.ID,
				"environment.create",
				[]byte(`{"workspaceId":`),
				centrifuge.ErrorBadRequest,
			},
			{
				"null_request",
				ownerCtx,
				owner.ID,
				"environment.get",
				[]byte(`null`),
				centrifuge.ErrorBadRequest,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				call(
					t,
					test.requestCtx,
					test.userID,
					test.method,
					test.data,
					test.want,
				)
			})
		}

		data := call(
			t,
			viewerCtx,
			viewer.ID,
			"environment.get",
			getData,
			nil,
		)

		item := requireRPCEnvironmentReply(
			t,
			data,
			workspace.ID,
			projectID,
		)

		if item.ID != created.ID ||
			item.Name != created.Name ||
			item.Slug != created.Slug {
			t.Fatal("rejected requests modified environment")
		}

		if publisher.calls != before {
			t.Fatal("failed or read-only RPC published an event")
		}

		requireRPCEnvironmentAuditCount(
			t,
			ctx,
			observer.Client,
			id,
			1,
		)
	})

	t.Run("preserves_committed_update_when_broker_fails", func(t *testing.T) {
		item, err := environmentService.Create(
			ctx,
			owner.ID,
			workspace.ID,
			projectID,
			environments.CreateInput{
				Name: "Broker Failure",
				Slug: "broker-failure",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		id := uuid.MustParse(item.ID)

		before := publisher.calls

		publisher.onPublish = func(
			workspaceID uuid.UUID,
			eventType realtime.WorkspaceEventType,
		) error {
			if workspaceID != workspace.ID ||
				eventType != realtime.EventEnvironmentUpdated {
				t.Error("unexpected publication")
			}

			return errors.New("broker unavailable")
		}

		defer func() {
			publisher.onPublish = nil
		}()

		call(
			t,
			ownerCtx,
			owner.ID,
			"environment.update",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				id,
				map[string]any{
					"name":        "Committed",
					"slug":        "committed",
					"description": "",
				},
			),
			nil,
		)

		record, err := observer.Client.Environment.Get(
			ctx,
			id,
		)
		if err != nil {
			t.Fatal(err)
		}

		if record.Slug != "committed" {
			t.Fatal("broker failure rolled back environment update")
		}

		if publisher.calls != before+1 {
			t.Fatal("expected one publication attempt")
		}

		requireRPCEnvironmentAudit(
			t,
			ctx,
			observer.Client,
			id,
			workspace.ID,
			owner.ID,
			audit.ActionEnvironmentUpdated,
		)
	})

	t.Run("does_not_publish_when_audit_persistence_fails", func(t *testing.T) {
		item, err := environmentService.Create(
			ctx,
			owner.ID,
			workspace.ID,
			projectID,
			environments.CreateInput{
				Name: "Rollback",
				Slug: "rollback",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		id := uuid.MustParse(item.ID)

		_, err = environmentService.Archive(
			ctx,
			owner.ID,
			workspace.ID,
			projectID,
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
								action == string(audit.ActionEnvironmentDeleted) {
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
			"environment.delete",
			rpcEnvironmentData(
				t,
				workspace.ID,
				projectID,
				id,
				map[string]any{
					"confirmationSlug": item.Slug,
				},
			),
			centrifuge.ErrorInternal,
		)

		record, err := observer.Client.Environment.Get(
			ctx,
			id,
		)
		if err != nil {
			t.Fatalf(
				"failed audit did not roll back deletion: %v",
				err,
			)
		}

		if record.ArchivedAt == nil ||
			record.Slug != item.Slug {
			t.Fatal("rollback changed environment state")
		}

		if publisher.calls != before {
			t.Fatal("rolled back mutation triggered publication")
		}

		requireRPCEnvironmentAuditCount(
			t,
			ctx,
			observer.Client,
			id,
			2,
		)
	})
}

func rpcEnvironmentData(
	t *testing.T,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	environmentID uuid.UUID,
	fields map[string]any,
) []byte {
	t.Helper()

	input := map[string]any{
		"workspaceId": workspaceID,
		"projectId":   projectID,
	}

	if environmentID != uuid.Nil {
		input["environmentId"] = environmentID
	}

	for key, value := range fields {
		input[key] = value
	}

	return rpcLifecycleJSON(t, input)
}

func requireRPCEnvironmentReply(
	t *testing.T,
	data []byte,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
) environments.Summary {
	t.Helper()

	var result environments.Summary

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	id, err := uuid.Parse(result.ID)

	if err != nil ||
		id == uuid.Nil ||
		result.WorkspaceID != workspaceID.String() ||
		result.ProjectID != projectID.String() ||
		result.Name == "" ||
		result.Slug == "" ||
		result.CreatedAt.IsZero() ||
		result.UpdatedAt.IsZero() {
		t.Fatalf(
			"unexpected environment response: %+v",
			result,
		)
	}

	return result
}

func requireRPCEnvironmentList(
	t *testing.T,
	data []byte,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	archived bool,
	expected ...string,
) {
	t.Helper()

	var result environments.ListResponse

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	if result.Environments == nil ||
		len(result.Environments) != len(expected) {
		t.Fatalf(
			"expected %d environments, got %+v",
			len(expected),
			result.Environments,
		)
	}

	for index, item := range result.Environments {
		if item.WorkspaceID != workspaceID.String() ||
			item.ProjectID != projectID.String() ||
			item.Slug != expected[index] ||
			(item.ArchivedAt != nil) != archived {
			t.Fatalf(
				"unexpected environment: %+v",
				item,
			)
		}
	}
}

func requireRPCEnvironmentAudit(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	environmentID uuid.UUID,
	workspaceID uuid.UUID,
	actorID uuid.UUID,
	action audit.Action,
) uuid.UUID {
	t.Helper()

	record, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(environmentID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceEnvironment),
			),
			auditevent.WorkspaceIDEQ(workspaceID),
			auditevent.ActorIDEQ(actorID),
			auditevent.ActorTypeEQ(
				auditevent.ActorTypeUser,
			),
			auditevent.ActionEQ(string(action)),
			auditevent.OutcomeEQ(
				auditevent.OutcomeSuccess,
			),
		).
		Only(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if record.RequestID == nil ||
		*record.RequestID == uuid.Nil {
		t.Fatal("environment audit event has no request ID")
	}

	return *record.RequestID
}

func requireRPCEnvironmentAuditCount(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	environmentID uuid.UUID,
	expected int,
) {
	t.Helper()

	count, err := client.AuditEvent.
		Query().
		Where(
			auditevent.ResourceIDEQ(environmentID),
			auditevent.ResourceTypeEQ(
				string(audit.ResourceEnvironment),
			),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d audit events, got %d",
			expected,
			count,
		)
	}
}

func requireRPCEnvironmentLogs(
	t *testing.T,
	data []byte,
	requestID uuid.UUID,
	method string,
	eventType realtime.WorkspaceEventType,
	environmentID uuid.UUID,
) {
	t.Helper()

	type logEntry struct {
		Message       string `json:"msg"`
		Method        string `json:"method"`
		Status        string `json:"status"`
		Action        string `json:"action"`
		EventType     string `json:"event_type"`
		RequestID     string `json:"request_id"`
		EnvironmentID string `json:"environment_id"`
	}

	mutationFound := false
	publicationFound := false
	completionFound := false

	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}

		var entry logEntry

		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatal(err)
		}

		if entry.RequestID != requestID.String() {
			continue
		}

		switch {
		case entry.Message == "environment mutation committed":
			if entry.Action != string(eventType) ||
				entry.EnvironmentID != environmentID.String() {
				t.Fatal("unexpected environment mutation log")
			}

			mutationFound = true

		case entry.Message == "workspace event published":
			if entry.EventType != string(eventType) {
				t.Fatal("unexpected workspace event log")
			}

			publicationFound = true

		case entry.Message == "rpc completed":
			if entry.Method != method ||
				entry.Status != "success" {
				t.Fatal("unexpected RPC completion log")
			}

			completionFound = true
		}
	}

	if !mutationFound ||
		!publicationFound ||
		!completionFound {
		t.Fatal("missing correlated environment logs")
	}
}

func registerRPCEnvironmentCleanup(
	t *testing.T,
	client *ent.Client,
	workspaceIDs ...uuid.UUID,
) {
	t.Helper()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		_, err := client.Environment.
			Delete().
			Where(
				environment.HasProjectWith(
					project.WorkspaceIDIn(workspaceIDs...),
				),
			).
			Exec(ctx)
		if err != nil {
			t.Errorf(
				"cleanup RPC environments failed: %v",
				err,
			)
		}
	})
}
