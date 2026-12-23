package rpc

import (
	"bufio"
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

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/project"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/session"
)

func TestProjectRPC(t *testing.T) {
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

	client := store.Client

	passwordHash, err := security.HashPassword(
		"integration-test-password",
	)
	if err != nil {
		t.Fatal(err)
	}

	owner := createRPCUser(t, ctx, client, passwordHash)
	viewer := createRPCUser(t, ctx, client, passwordHash)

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
		viewer.ID,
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

	sessionManager := scs.New()

	router := NewRouter(
		authService,
		sessionManager,
		workspaceService,
		projectService,
		environments.NewService(client, workspaceService),
		targets.NewService(client, workspaceService),
	)

	ownerCtx := createRPCSession(
		t,
		ctx,
		sessionManager,
		owner.ID,
	)

	viewerCtx := createRPCSession(
		t,
		ctx,
		sessionManager,
		viewer.ID,
	)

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

	t.Cleanup(func() {
		slog.SetDefault(previousLogger)
	})

	createData, err := json.Marshal(
		createProjectRequest{
			WorkspaceID: workspace.ID,
			CreateInput: projects.CreateInput{
				Name:        "RPC Integration Project",
				Slug:        "rpc-integration",
				Description: "Created through RPC",
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	listData, err := json.Marshal(
		listProjectsRequest{
			WorkspaceID: workspace.ID,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	foreignListData, err := json.Marshal(
		listProjectsRequest{
			WorkspaceID: foreignWorkspace.ID,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("creates project with correlated audit event", func(t *testing.T) {
		logs.Reset()

		reply, err := router.handleRPC(
			ownerCtx,
			owner.ID.String(),
			centrifuge.RPCEvent{
				Method: "project.create",
				Data:   createData,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		var result projects.Summary

		if err := json.Unmarshal(reply.Data, &result); err != nil {
			t.Fatal(err)
		}

		projectID, err := uuid.Parse(result.ID)
		if err != nil || projectID == uuid.Nil {
			t.Fatalf("invalid project ID: %q", result.ID)
		}

		if result.WorkspaceID != workspace.ID.String() {
			t.Errorf("unexpected workspace: %s", result.WorkspaceID)
		}

		if result.Slug != "rpc-integration" {
			t.Errorf("unexpected slug: %s", result.Slug)
		}

		event, err := client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(workspace.ID),
				auditevent.ActorIDEQ(owner.ID),
				auditevent.ResourceIDEQ(projectID),
				auditevent.ActionEQ("project.created"),
			).
			Only(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if event.Outcome != auditevent.OutcomeSuccess {
			t.Errorf("unexpected audit outcome: %s", event.Outcome)
		}

		if event.RequestID == nil || *event.RequestID == uuid.Nil {
			t.Fatal("audit event has no request ID")
		}

		assertProjectRPCLogs(
			t,
			logs.Bytes(),
			*event.RequestID,
		)
	})

	t.Run("owner and viewer can list projects", func(t *testing.T) {
		tests := []struct {
			name   string
			ctx    context.Context
			userID uuid.UUID
		}{
			{
				name:   "owner",
				ctx:    ownerCtx,
				userID: owner.ID,
			},
			{
				name:   "viewer",
				ctx:    viewerCtx,
				userID: viewer.ID,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				reply, err := router.handleRPC(
					tt.ctx,
					tt.userID.String(),
					centrifuge.RPCEvent{
						Method: "project.list",
						Data:   listData,
					},
				)
				if err != nil {
					t.Fatal(err)
				}

				var result projects.ListResponse

				if err := json.Unmarshal(
					reply.Data,
					&result,
				); err != nil {
					t.Fatal(err)
				}

				if len(result.Projects) != 1 {
					t.Fatalf(
						"expected one project, got %d",
						len(result.Projects),
					)
				}

				if result.Projects[0].Slug != "rpc-integration" {
					t.Error("unexpected project")
				}
			})
		}
	})

	tests := []struct {
		name   string
		ctx    context.Context
		userID uuid.UUID
		method string
		data   []byte
		want   error
	}{
		{
			name:   "viewer cannot create projects",
			ctx:    viewerCtx,
			userID: viewer.ID,
			method: "project.create",
			data:   createData,
			want:   centrifuge.ErrorPermissionDenied,
		},
		{
			name:   "isolates foreign workspaces",
			ctx:    ownerCtx,
			userID: owner.ID,
			method: "project.list",
			data:   foreignListData,
			want:   centrifuge.ErrorPermissionDenied,
		},
		{
			name:   "rejects duplicate slug",
			ctx:    ownerCtx,
			userID: owner.ID,
			method: "project.create",
			data:   createData,
			want:   errProjectConflict,
		},
		{
			name:   "rejects manipulated user ID",
			ctx:    ownerCtx,
			userID: owner.ID,
			method: "project.list",
			data: []byte(
				`{"workspaceId":"` +
					workspace.ID.String() +
					`","userId":"` +
					viewer.ID.String() +
					`"}`,
			),
			want: centrifuge.ErrorBadRequest,
		},
		{
			name:   "rejects missing workspace ID",
			ctx:    ownerCtx,
			userID: owner.ID,
			method: "project.list",
			data:   []byte(`{}`),
			want:   centrifuge.ErrorBadRequest,
		},
		{
			name:   "rejects missing session",
			ctx:    ctx,
			userID: owner.ID,
			method: "project.list",
			data:   listData,
			want:   centrifuge.ErrorUnauthorized,
		},
		{
			name:   "rejects mismatched session identity",
			ctx:    ownerCtx,
			userID: viewer.ID,
			method: "project.list",
			data:   listData,
			want:   centrifuge.ErrorUnauthorized,
		},
		{
			name:   "rejects unknown method",
			ctx:    ownerCtx,
			userID: owner.ID,
			method: "project.unknown",
			data:   listData,
			want:   centrifuge.ErrorMethodNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := router.handleRPC(
				tt.ctx,
				tt.userID.String(),
				centrifuge.RPCEvent{
					Method: tt.method,
					Data:   tt.data,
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

	t.Run("failed requests create no additional projects or success events", func(t *testing.T) {
		projectCount, err := client.Project.Query().
			Where(project.WorkspaceIDEQ(workspace.ID)).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if projectCount != 1 {
			t.Errorf("expected 1 project, got %d", projectCount)
		}

		auditCount, err := client.AuditEvent.Query().
			Where(
				auditevent.WorkspaceIDEQ(workspace.ID),
				auditevent.ActionEQ("project.created"),
				auditevent.OutcomeEQ(auditevent.OutcomeSuccess),
			).
			Count(ctx)
		if err != nil {
			t.Fatal(err)
		}

		if auditCount != 1 {
			t.Errorf("expected 1 audit event, got %d", auditCount)
		}
	})
}

func createRPCUser(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	passwordHash string,
) *ent.User {
	t.Helper()

	suffix := uuid.NewString()

	user, err := client.User.Create().
		SetEmail("rpc-" + suffix + "@example.com").
		SetDisplayName("RPC Test User").
		SetPasswordHash(passwordHash).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := client.User.DeleteOneID(user.ID).
			Exec(cleanupCtx); err != nil {
			t.Errorf("delete test user: %v", err)
		}
	})

	return user
}

func createRPCWorkspace(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
) *ent.Workspace {
	t.Helper()

	workspace, err := client.Workspace.Create().
		SetName("RPC Test Workspace").
		SetSlug("rpc-" + uuid.NewString()).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if _, err := client.AuditEvent.Delete().
			Where(auditevent.WorkspaceIDEQ(workspace.ID)).
			Exec(cleanupCtx); err != nil {
			t.Errorf("delete audit events: %v", err)
		}

		if _, err := client.Project.Delete().
			Where(project.WorkspaceIDEQ(workspace.ID)).
			Exec(cleanupCtx); err != nil {
			t.Errorf("delete projects: %v", err)
		}

		if _, err := client.WorkspaceMembership.Delete().
			Where(workspacemembership.WorkspaceIDEQ(workspace.ID)).
			Exec(cleanupCtx); err != nil {
			t.Errorf("delete memberships: %v", err)
		}

		if err := client.Workspace.DeleteOneID(workspace.ID).
			Exec(cleanupCtx); err != nil {
			t.Errorf("delete test workspace: %v", err)
		}
	})

	return workspace
}

func createRPCMembership(
	t *testing.T,
	ctx context.Context,
	client *ent.Client,
	userID uuid.UUID,
	workspaceID uuid.UUID,
	role workspacemembership.Role,
) {
	t.Helper()

	_, err := client.WorkspaceMembership.Create().
		SetUserID(userID).
		SetWorkspaceID(workspaceID).
		SetRole(role).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
}

func createRPCSession(
	t *testing.T,
	ctx context.Context,
	sessions *scs.SessionManager,
	userID uuid.UUID,
) context.Context {
	t.Helper()

	sessionCtx, err := sessions.Load(ctx, "")
	if err != nil {
		t.Fatal(err)
	}

	sessions.Put(
		sessionCtx,
		session.UserIDKey,
		userID.String(),
	)

	token, _, err := sessions.Commit(sessionCtx)
	if err != nil {
		t.Fatal(err)
	}

	return context.WithValue(
		ctx,
		sessionTokenKey{},
		token,
	)
}

func assertProjectRPCLogs(
	t *testing.T,
	data []byte,
	requestID uuid.UUID,
) {
	t.Helper()

	var serviceLogFound bool
	var rpcLogFound bool

	scanner := bufio.NewScanner(bytes.NewReader(data))

	for scanner.Scan() {
		var entry struct {
			Message   string `json:"msg"`
			Method    string `json:"method"`
			Status    string `json:"status"`
			RequestID string `json:"request_id"`
		}

		if err := json.Unmarshal(
			scanner.Bytes(),
			&entry,
		); err != nil {
			t.Fatal(err)
		}

		switch {
		case entry.Message == "project created":
			serviceLogFound = true

		case entry.Message == "rpc completed" &&
			entry.Method == "project.create" &&
			entry.Status == "success":

			rpcLogFound = true

		default:
			continue
		}

		if entry.RequestID != requestID.String() {
			t.Errorf(
				"request ID mismatch: expected %s, got %s",
				requestID,
				entry.RequestID,
			)
		}
	}

	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}

	if !serviceLogFound {
		t.Error("project service log not found")
	}

	if !rpcLogFound {
		t.Error("RPC completion log not found")
	}
}
