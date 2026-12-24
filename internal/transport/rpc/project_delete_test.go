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
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectDeleteRPC(t *testing.T) {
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
		userID uuid.UUID,
		workspaceID uuid.UUID,
		slug string,
		archived bool,
	) projects.Summary {
		t.Helper()

		result, err := projectService.Create(
			ctx,
			userID,
			workspaceID,
			projects.CreateInput{
				Name:        "Project Deletion Test",
				Slug:        slug,
				Description: "Deletion RPC integration test",
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		if !archived {
			return result
		}

		lifecycle, err := projectService.Archive(
			logging.WithRequestID(ctx, uuid.New()),
			userID,
			workspaceID,
			rpcLifecycleProjectID(t, result),
		)
		if err != nil {
			t.Fatal(err)
		}

		if !lifecycle.Changed ||
			lifecycle.Project.ArchivedAt == nil {
			t.Fatal("expected project to be archived")
		}

		return lifecycle.Project
	}

	archived := createProject(
		t,
		owner.ID,
		workspace.ID,
		"archived-project",
		true,
	)

	active := createProject(
		t,
		owner.ID,
		workspace.ID,
		"active-project",
		false,
	)

	foreign := createProject(
		t,
		foreignOwner.ID,
		foreignWorkspace.ID,
		"archived-project",
		true,
	)

	projectID := rpcLifecycleProjectID(t, archived)
	activeID := rpcLifecycleProjectID(t, active)
	foreignID := rpcLifecycleProjectID(t, foreign)

	input := rpcProjectDeleteData(
		t,
		workspace.ID,
		projectID,
		archived.Slug,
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
			t.Fatalf(
				"%s: failed request returned data",
				method,
			)
		}

		return reply.Data
	}

	t.Run("rejects unauthorized and invalid deletion requests", func(t *testing.T) {
		before := publisher.calls

		tests := []struct {
			name        string
			requestCtx  context.Context
			userID      uuid.UUID
			data        []byte
			expectedErr error
		}{
			{
				name:        "admin",
				requestCtx:  adminCtx,
				userID:      admin.ID,
				data:        input,
				expectedErr: centrifuge.ErrorPermissionDenied,
			},
			{
				name:        "member",
				requestCtx:  memberCtx,
				userID:      member.ID,
				data:        input,
				expectedErr: centrifuge.ErrorPermissionDenied,
			},
			{
				name:        "viewer",
				requestCtx:  viewerCtx,
				userID:      viewer.ID,
				data:        input,
				expectedErr: centrifuge.ErrorPermissionDenied,
			},
			{
				name:        "outsider",
				requestCtx:  foreignCtx,
				userID:      foreignOwner.ID,
				data:        input,
				expectedErr: centrifuge.ErrorPermissionDenied,
			},
			{
				name:        "missing session",
				requestCtx:  ctx,
				userID:      owner.ID,
				data:        input,
				expectedErr: centrifuge.ErrorUnauthorized,
			},
			{
				name:        "mismatched session identity",
				requestCtx:  viewerCtx,
				userID:      owner.ID,
				data:        input,
				expectedErr: centrifuge.ErrorUnauthorized,
			},
			{
				name:       "active project",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					workspace.ID,
					activeID,
					active.Slug,
				),
				expectedErr: errProjectConflict,
			},
			{
				name:       "incorrect slug confirmation",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					workspace.ID,
					projectID,
					"incorrect-slug",
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "empty slug confirmation",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					workspace.ID,
					projectID,
					"",
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "foreign workspace",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					foreignWorkspace.ID,
					foreignID,
					foreign.Slug,
				),
				expectedErr: centrifuge.ErrorPermissionDenied,
			},
			{
				name:       "foreign project ID",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					workspace.ID,
					foreignID,
					foreign.Slug,
				),
				expectedErr: errProjectNotFound,
			},
			{
				name:       "missing project",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					workspace.ID,
					uuid.New(),
					archived.Slug,
				),
				expectedErr: errProjectNotFound,
			},
			{
				name:       "missing workspace ID",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					uuid.Nil,
					projectID,
					archived.Slug,
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "missing project ID",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcProjectDeleteData(
					t,
					workspace.ID,
					uuid.Nil,
					archived.Slug,
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "missing confirmation field",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId": workspace.ID,
						"projectId":   projectID,
					},
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "null confirmation",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId":      workspace.ID,
						"projectId":        projectID,
						"confirmationSlug": nil,
					},
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "non-string confirmation",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId":      workspace.ID,
						"projectId":        projectID,
						"confirmationSlug": true,
					},
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "client supplied actor",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId":      workspace.ID,
						"projectId":        projectID,
						"confirmationSlug": archived.Slug,
						"userId":           owner.ID,
					},
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:       "client supplied role",
				requestCtx: ownerCtx,
				userID:     owner.ID,
				data: rpcLifecycleJSON(
					t,
					map[string]any{
						"workspaceId":      workspace.ID,
						"projectId":        projectID,
						"confirmationSlug": archived.Slug,
						"role":             "owner",
					},
				),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:        "malformed JSON",
				requestCtx:  ownerCtx,
				userID:      owner.ID,
				data:        []byte(`{"workspaceId":`),
				expectedErr: centrifuge.ErrorBadRequest,
			},
			{
				name:        "null request",
				requestCtx:  ownerCtx,
				userID:      owner.ID,
				data:        []byte(`null`),
				expectedErr: centrifuge.ErrorBadRequest,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				call(
					t,
					test.requestCtx,
					test.userID,
					"project.delete",
					test.data,
					test.expectedErr,
				)
			})
		}

		if publisher.calls != before {
			t.Fatal("rejected deletion triggered publication")
		}

		for _, item := range []projects.Summary{
			archived,
			active,
			foreign,
		} {
			id := rpcLifecycleProjectID(t, item)

			record, err := observer.Client.Project.Get(ctx, id)
			if err != nil {
				t.Fatalf(
					"rejected deletion removed project: %v",
					err,
				)
			}

			if record.Slug != item.Slug ||
				(record.ArchivedAt != nil) !=
					(item.ArchivedAt != nil) {
				t.Fatal("rejected deletion modified project")
			}

			requireRPCProjectDeletionAuditCount(
				t,
				ctx,
				observer.Client,
				id,
				0,
			)
		}
	})

	t.Run("deletes project and publishes only after commit", func(t *testing.T) {
		before := publisher.calls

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

		publisher.onPublish = func(
			workspaceID uuid.UUID,
			eventType realtime.WorkspaceEventType,
		) error {
			if workspaceID != workspace.ID ||
				eventType != realtime.EventProjectDeleted {
				t.Errorf(
					"unexpected publication: %s %s",
					workspaceID,
					eventType,
				)
			}

			_, err := observer.Client.Project.Get(
				ctx,
				projectID,
			)
			if !ent.IsNotFound(err) {
				t.Fatalf(
					"deletion was not committed before publication: %v",
					err,
				)
			}

			requireRPCProjectLifecycleAudit(
				t,
				ctx,
				observer.Client,
				projectID,
				workspace.ID,
				owner.ID,
				audit.ActionProjectDeleted,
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
			"project.delete",
			input,
			nil,
		)

		requireRPCProjectDeleteReply(
			t,
			data,
			workspace.ID,
			projectID,
		)

		if publisher.calls != before+1 {
			t.Fatal("expected exactly one deletion publication")
		}

		event, err := observer.Client.AuditEvent.
			Query().
			Where(
				auditevent.ResourceIDEQ(projectID),
				auditevent.ActionEQ(
					string(audit.ActionProjectDeleted),
				),
			).
			Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if event.RequestID == nil {
			t.Fatal("deletion audit event has no request ID")
		}

		requireRPCProjectDeletionLogs(
			t,
			logs.Bytes(),
			*event.RequestID,
			projectID,
		)

		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			1,
		)
	})

	t.Run("deleted project disappears from project queries", func(t *testing.T) {
		call(
			t,
			viewerCtx,
			viewer.ID,
			"project.get",
			projectGetRequestData(
				t,
				workspace.ID,
				projectID,
			),
			errProjectNotFound,
		)

		data := call(
			t,
			viewerCtx,
			viewer.ID,
			"project.list",
			rpcLifecycleListData(
				t,
				workspace.ID,
				true,
			),
			nil,
		)

		requireRPCProjectLifecycleList(
			t,
			data,
			[]projects.Summary{},
			true,
		)

		data = call(
			t,
			viewerCtx,
			viewer.ID,
			"project.list",
			rpcLifecycleListData(
				t,
				workspace.ID,
				false,
			),
			nil,
		)

		requireRPCProjectLifecycleList(
			t,
			data,
			[]projects.Summary{active},
			false,
		)
	})

	t.Run("repeated deletion and restoration do not publish", func(t *testing.T) {
		before := publisher.calls

		call(
			t,
			ownerCtx,
			owner.ID,
			"project.delete",
			input,
			errProjectNotFound,
		)

		call(
			t,
			ownerCtx,
			owner.ID,
			"project.restore",
			projectGetRequestData(
				t,
				workspace.ID,
				projectID,
			),
			errProjectNotFound,
		)

		if publisher.calls != before {
			t.Fatal("operation on deleted project triggered publication")
		}

		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			observer.Client,
			projectID,
			1,
		)
	})

	t.Run("preserves committed deletion when publication fails", func(t *testing.T) {
		item := createProject(
			t,
			owner.ID,
			workspace.ID,
			"publication-failure",
			true,
		)

		id := rpcLifecycleProjectID(t, item)

		before := publisher.calls

		publisher.onPublish = func(
			workspaceID uuid.UUID,
			eventType realtime.WorkspaceEventType,
		) error {
			if workspaceID != workspace.ID ||
				eventType != realtime.EventProjectDeleted {
				t.Error("unexpected deletion publication")
			}

			return errors.New("broker unavailable")
		}

		defer func() {
			publisher.onPublish = nil
		}()

		data := call(
			t,
			ownerCtx,
			owner.ID,
			"project.delete",
			rpcProjectDeleteData(
				t,
				workspace.ID,
				id,
				item.Slug,
			),
			nil,
		)

		requireRPCProjectDeleteReply(
			t,
			data,
			workspace.ID,
			id,
		)

		if publisher.calls != before+1 {
			t.Fatal("expected one deletion publication attempt")
		}

		_, err := observer.Client.Project.Get(ctx, id)
		if !ent.IsNotFound(err) {
			t.Fatalf(
				"publication failure must not roll back deletion: %v",
				err,
			)
		}

		requireRPCProjectLifecycleAudit(
			t,
			ctx,
			observer.Client,
			id,
			workspace.ID,
			owner.ID,
			audit.ActionProjectDeleted,
		)

		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			observer.Client,
			id,
			1,
		)
	})

	t.Run("does not publish when deletion audit persistence fails", func(t *testing.T) {
		item := createProject(
			t,
			owner.ID,
			workspace.ID,
			"rollback-delete",
			true,
		)

		id := rpcLifecycleProjectID(t, item)

		initial, err := observer.Client.Project.Get(ctx, id)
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
								action == string(audit.ActionProjectDeleted) {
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
			"project.delete",
			rpcProjectDeleteData(
				t,
				workspace.ID,
				id,
				item.Slug,
			),
			centrifuge.ErrorInternal,
		)

		current, err := observer.Client.Project.Get(ctx, id)
		if err != nil {
			t.Fatalf(
				"deletion rollback did not preserve project: %v",
				err,
			)
		}

		if initial.ArchivedAt == nil ||
			current.ArchivedAt == nil ||
			!initial.ArchivedAt.Equal(*current.ArchivedAt) ||
			!initial.UpdatedAt.Equal(current.UpdatedAt) ||
			current.Slug != initial.Slug ||
			current.Name != initial.Name ||
			current.Description != initial.Description {
			t.Fatal("deletion rollback changed project metadata")
		}

		if publisher.calls != before {
			t.Fatal("rolled back deletion triggered publication")
		}

		requireRPCProjectDeletionAuditCount(
			t,
			ctx,
			observer.Client,
			id,
			0,
		)

		requireRPCProjectLifecycleAuditCount(
			t,
			ctx,
			observer.Client,
			id,
			1,
		)
	})
}

func rpcProjectDeleteData(
	t *testing.T,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
	confirmationSlug string,
) []byte {
	t.Helper()

	return rpcLifecycleJSON(
		t,
		map[string]any{
			"workspaceId":      workspaceID,
			"projectId":        projectID,
			"confirmationSlug": confirmationSlug,
		},
	)
}

func requireRPCProjectDeleteReply(
	t *testing.T,
	data []byte,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
) {
	t.Helper()

	var fields map[string]json.RawMessage

	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}

	if len(fields) != 2 {
		t.Fatalf("unexpected deletion response: %s", data)
	}

	var result projects.DeleteResult

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	if result.WorkspaceID != workspaceID.String() ||
		result.ProjectID != projectID.String() {
		t.Fatalf(
			"unexpected deletion response: %+v",
			result,
		)
	}
}

func requireRPCProjectDeletionAuditCount(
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
			auditevent.ResourceTypeEQ(string(audit.ResourceProject)),
			auditevent.ActionEQ(string(audit.ActionProjectDeleted)),
		).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d deletion audit events, got %d",
			expected,
			count,
		)
	}
}

func requireRPCProjectDeletionLogs(
	t *testing.T,
	data []byte,
	requestID uuid.UUID,
	projectID uuid.UUID,
) {
	t.Helper()

	type logEntry struct {
		Message   string `json:"msg"`
		Method    string `json:"method"`
		Status    string `json:"status"`
		EventType string `json:"event_type"`
		RequestID string `json:"request_id"`
		ProjectID string `json:"project_id"`
	}

	deletionFound := false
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

		switch {
		case entry.Message == "project deleted":
			if entry.ProjectID != projectID.String() ||
				entry.RequestID != requestID.String() {
				t.Fatalf(
					"unexpected project deletion log: %+v",
					entry,
				)
			}

			deletionFound = true

		case entry.Message == "workspace event published" &&
			entry.EventType == string(realtime.EventProjectDeleted):

			if entry.RequestID != requestID.String() {
				t.Fatalf(
					"publication request ID mismatch: %+v",
					entry,
				)
			}

			publicationFound = true

		case entry.Message == "rpc completed" &&
			entry.Method == "project.delete":

			if entry.Status != "success" ||
				entry.RequestID != requestID.String() {
				t.Fatalf(
					"unexpected RPC completion log: %+v",
					entry,
				)
			}

			completionFound = true
		}
	}

	if !deletionFound ||
		!publicationFound ||
		!completionFound {
		t.Fatal("missing correlated deletion logs")
	}
}
