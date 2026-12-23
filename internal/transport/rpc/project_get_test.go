package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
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
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/logging"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestProjectGetRPC(t *testing.T) {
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
		viewer.ID,
		foreignWorkspace.ID,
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

	primary, err := projectService.Create(
		ctx,
		owner.ID,
		workspace.ID,
		projects.CreateInput{
			Name:        "Primary Application",
			Slug:        "primary-application",
			Description: "Primary workspace project",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	secondary, err := projectService.Create(
		ctx,
		foreignOwner.ID,
		foreignWorkspace.ID,
		projects.CreateInput{
			Name:        "Secondary Application",
			Slug:        "secondary-application",
			Description: "Secondary workspace project",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	primaryID, err := uuid.Parse(primary.ID)
	if err != nil {
		t.Fatal(err)
	}

	secondaryID, err := uuid.Parse(secondary.ID)
	if err != nil {
		t.Fatal(err)
	}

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

	foreignOwnerCtx := createRPCSession(
		t,
		ctx,
		sessions,
		foreignOwner.ID,
	)

	missingID := uuid.New()

	primaryData := projectGetRequestData(
		t,
		workspace.ID,
		primaryID,
	)

	secondaryData := projectGetRequestData(
		t,
		foreignWorkspace.ID,
		secondaryID,
	)

	missingData := projectGetRequestData(
		t,
		workspace.ID,
		missingID,
	)

	wrongWorkspaceData := projectGetRequestData(
		t,
		workspace.ID,
		secondaryID,
	)

	t.Run("validates RPC requests and structured logs", func(t *testing.T) {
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

		requestIDs := make(map[uuid.UUID]struct{})

		tests := []struct {
			name   string
			ctx    context.Context
			userID uuid.UUID
			data   []byte
			want   *projects.Summary
			err    error
			status string
		}{
			{
				name:   "owner can retrieve project",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   primaryData,
				want:   &primary,
				status: "success",
			},
			{
				name:   "viewer can retrieve project",
				ctx:    viewerCtx,
				userID: viewer.ID,
				data:   primaryData,
				want:   &primary,
				status: "success",
			},
			{
				name:   "viewer can retrieve another authorized project",
				ctx:    viewerCtx,
				userID: viewer.ID,
				data:   secondaryData,
				want:   &secondary,
				status: "success",
			},
			{
				name:   "missing project",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   missingData,
				err:    errProjectNotFound,
				status: "not_found",
			},
			{
				name:   "foreign project ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   wrongWorkspaceData,
				err:    errProjectNotFound,
				status: "not_found",
			},
			{
				name:   "workspace mismatch despite membership in both",
				ctx:    viewerCtx,
				userID: viewer.ID,
				data:   wrongWorkspaceData,
				err:    errProjectNotFound,
				status: "not_found",
			},
			{
				name:   "unauthorized workspace",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   secondaryData,
				err:    centrifuge.ErrorPermissionDenied,
				status: "permission_denied",
			},
			{
				name:   "outsider cannot retrieve project",
				ctx:    foreignOwnerCtx,
				userID: foreignOwner.ID,
				data:   primaryData,
				err:    centrifuge.ErrorPermissionDenied,
				status: "permission_denied",
			},
			{
				name:   "missing session",
				ctx:    ctx,
				userID: owner.ID,
				data:   primaryData,
				err:    centrifuge.ErrorUnauthorized,
				status: "unauthorized",
			},
			{
				name:   "mismatched session identity",
				ctx:    ownerCtx,
				userID: viewer.ID,
				data:   primaryData,
				err:    centrifuge.ErrorUnauthorized,
				status: "unauthorized",
			},
			{
				name:   "missing workspace ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectGetRequestData(
					t,
					uuid.Nil,
					primaryID,
				),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
			{
				name:   "missing project ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: projectGetRequestData(
					t,
					workspace.ID,
					uuid.Nil,
				),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
			{
				name:   "empty JSON object",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   []byte(`{}`),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
			{
				name:   "malformed JSON",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   []byte(`{"projectId":`),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
			{
				name:   "invalid UUID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: []byte(
					`{"workspaceId":"invalid","projectId":"invalid"}`,
				),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
			{
				name:   "rejects client supplied user ID",
				ctx:    ownerCtx,
				userID: owner.ID,
				data: []byte(
					`{"workspaceId":"` + workspace.ID.String() +
						`","projectId":"` + primaryID.String() +
						`","userId":"` + viewer.ID.String() + `"}`,
				),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
			{
				name:   "null request",
				ctx:    ownerCtx,
				userID: owner.ID,
				data:   []byte(`null`),
				err:    centrifuge.ErrorBadRequest,
				status: "bad_request",
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				logs.Reset()

				reply, err := router.handleRPC(
					test.ctx,
					test.userID.String(),
					centrifuge.RPCEvent{
						Method: "project.get",
						Data:   test.data,
					},
				)

				if test.err != nil {
					if !errors.Is(err, test.err) {
						t.Fatalf(
							"expected %v, got %v",
							test.err,
							err,
						)
					}

					if len(reply.Data) != 0 {
						t.Error("failed RPC returned project data")
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}

					requireProjectGetReply(
						t,
						reply.Data,
						*test.want,
					)
				}

				requestID := requireProjectGetLog(
					t,
					logs.Bytes(),
					test.userID,
					test.status,
				)

				if _, exists := requestIDs[requestID]; exists {
					t.Errorf(
						"duplicate request ID: %s",
						requestID,
					)
				}

				requestIDs[requestID] = struct{}{}
			})
		}
	})

	t.Run("returns project details through WebSocket", func(t *testing.T) {
		node, err := centrifuge.New(centrifuge.Config{})
		if err != nil {
			t.Fatal(err)
		}

		router.Register(node)

		t.Cleanup(func() {
			shutdownCtx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			if err := node.Shutdown(shutdownCtx); err != nil {
				t.Errorf("shutdown centrifuge: %v", err)
			}
		})

		if err := node.Run(); err != nil {
			t.Fatal(err)
		}

		handler := router.Authenticate(
			centrifuge.NewWebsocketHandler(
				node,
				centrifuge.WebsocketConfig{},
			),
		)

		server := httptest.NewServer(handler)

		t.Cleanup(server.Close)

		endpoint := "ws" +
			strings.TrimPrefix(server.URL, "http") +
			"/ws"

		ownerClient := connectWebSocketTestClient(
			t,
			ctx,
			endpoint,
			sessions.Cookie.Name,
			sessionToken(ownerCtx),
		)

		viewerClient := connectWebSocketTestClient(
			t,
			ctx,
			endpoint,
			sessions.Cookie.Name,
			sessionToken(viewerCtx),
		)

		t.Run("owner receives project metadata", func(t *testing.T) {
			reply, err := ownerClient.RPC(
				ctx,
				"project.get",
				primaryData,
			)
			if err != nil {
				t.Fatal(err)
			}

			requireProjectGetReply(
				t,
				reply.Data,
				primary,
			)
		})

		t.Run("viewer receives project metadata", func(t *testing.T) {
			reply, err := viewerClient.RPC(
				ctx,
				"project.get",
				primaryData,
			)
			if err != nil {
				t.Fatal(err)
			}

			requireProjectGetReply(
				t,
				reply.Data,
				primary,
			)
		})

		t.Run("missing and foreign projects return identical errors", func(t *testing.T) {
			for _, data := range [][]byte{
				missingData,
				wrongWorkspaceData,
			} {
				_, err := ownerClient.RPC(
					ctx,
					"project.get",
					data,
				)

				requireWebSocketErrorCode(
					t,
					err,
					404,
				)
			}
		})

		t.Run("rejects foreign workspace", func(t *testing.T) {
			_, err := ownerClient.RPC(
				ctx,
				"project.get",
				secondaryData,
			)

			requireWebSocketErrorCode(
				t,
				err,
				centrifuge.ErrorPermissionDenied.Code,
			)
		})

		t.Run("rejects missing project ID", func(t *testing.T) {
			_, err := ownerClient.RPC(
				ctx,
				"project.get",
				projectGetRequestData(
					t,
					workspace.ID,
					uuid.Nil,
				),
			)

			requireWebSocketErrorCode(
				t,
				err,
				centrifuge.ErrorBadRequest.Code,
			)
		})

		t.Run("rejects revoked workspace membership", func(t *testing.T) {
			count, err := client.WorkspaceMembership.
				Delete().
				Where(
					workspacemembership.UserIDEQ(viewer.ID),
					workspacemembership.WorkspaceIDEQ(workspace.ID),
				).
				Exec(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if count != 1 {
				t.Fatalf(
					"expected one removed membership, got %d",
					count,
				)
			}

			_, err = viewerClient.RPC(
				ctx,
				"project.get",
				primaryData,
			)

			requireWebSocketErrorCode(
				t,
				err,
				centrifuge.ErrorPermissionDenied.Code,
			)

			reply, err := viewerClient.RPC(
				ctx,
				"project.get",
				secondaryData,
			)
			if err != nil {
				t.Fatal(err)
			}

			requireProjectGetReply(
				t,
				reply.Data,
				secondary,
			)
		})

		t.Run("rejects RPC after session invalidation", func(t *testing.T) {
			if err := sessions.Store.Delete(
				sessionToken(ownerCtx),
			); err != nil {
				t.Fatal(err)
			}

			_, err := ownerClient.RPC(
				ctx,
				"project.get",
				primaryData,
			)

			requireWebSocketErrorCode(
				t,
				err,
				centrifuge.ErrorUnauthorized.Code,
			)
		})
	})

	t.Run("read requests create no audit events", func(t *testing.T) {
		for _, projectID := range []uuid.UUID{
			primaryID,
			secondaryID,
		} {
			events, err := client.AuditEvent.
				Query().
				Where(auditevent.ResourceIDEQ(projectID)).
				All(ctx)
			if err != nil {
				t.Fatal(err)
			}

			if len(events) != 1 {
				t.Fatalf(
					"expected one creation audit event, got %d",
					len(events),
				)
			}

			if events[0].Action != "project.created" {
				t.Errorf(
					"unexpected audit action: %s",
					events[0].Action,
				)
			}
		}
	})
}

func projectGetRequestData(
	t *testing.T,
	workspaceID uuid.UUID,
	projectID uuid.UUID,
) []byte {
	t.Helper()

	data, err := json.Marshal(getProjectRequest{
		WorkspaceID: workspaceID,
		ProjectID:   projectID,
	})
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func requireProjectGetReply(
	t *testing.T,
	data []byte,
	expected projects.Summary,
) {
	t.Helper()

	var result projects.Summary

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	if result.ID != expected.ID ||
		result.WorkspaceID != expected.WorkspaceID ||
		result.Name != expected.Name ||
		result.Slug != expected.Slug ||
		result.Description != expected.Description {

		t.Errorf(
			"expected project %+v, got %+v",
			expected,
			result,
		)
	}

	if result.CreatedAt.IsZero() ||
		result.UpdatedAt.IsZero() {

		t.Error("project timestamps are missing")
	}
}

func requireProjectGetLog(
	t *testing.T,
	data []byte,
	userID uuid.UUID,
	expectedStatus string,
) uuid.UUID {
	t.Helper()

	scanner := bufio.NewScanner(bytes.NewReader(data))

	var requestID uuid.UUID
	var completionCount int

	for scanner.Scan() {
		var entry struct {
			Message    string `json:"msg"`
			Method     string `json:"method"`
			UserID     string `json:"user_id"`
			Status     string `json:"status"`
			RequestID  string `json:"request_id"`
			DurationMS *int64 `json:"duration_ms"`
		}

		if err := json.Unmarshal(
			scanner.Bytes(),
			&entry,
		); err != nil {
			t.Fatal(err)
		}

		if entry.Message != "rpc completed" {
			continue
		}

		completionCount++

		if entry.Method != "project.get" {
			t.Errorf(
				"unexpected RPC log method: %s",
				entry.Method,
			)
		}

		if entry.UserID != userID.String() {
			t.Errorf(
				"unexpected RPC log user: %s",
				entry.UserID,
			)
		}

		if entry.Status != expectedStatus {
			t.Errorf(
				"expected RPC status %s, got %s",
				expectedStatus,
				entry.Status,
			)
		}

		if entry.DurationMS == nil ||
			*entry.DurationMS < 0 {

			t.Error("invalid RPC duration")
		}

		parsedID, err := uuid.Parse(entry.RequestID)
		if err != nil || parsedID == uuid.Nil {
			t.Fatalf(
				"invalid request ID: %q",
				entry.RequestID,
			)
		}

		requestID = parsedID
	}

	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}

	if completionCount != 1 {
		t.Fatalf(
			"expected one RPC completion log, got %d",
			completionCount,
		)
	}

	return requestID
}
