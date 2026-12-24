package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/centrifugal/centrifuge"
	centrifugeclient "github.com/centrifugal/centrifuge-go"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

func TestWebSocketProjectEvents(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("websocket integration tests require swellfin_test")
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

	node, err := centrifuge.New(centrifuge.Config{})
	if err != nil {
		t.Fatal(err)
	}

	router.Register(node)

	if err := node.Run(); err != nil {
		t.Fatal(err)
	}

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

	ownerCtx := createRPCSession(
		t, ctx, sessions, owner.ID,
	)

	viewerCtx := createRPCSession(
		t, ctx, sessions, viewer.ID,
	)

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

	channel := realtime.WorkspaceChannel(workspace.ID)

	subscription, err := viewerClient.NewSubscription(
		channel,
	)
	if err != nil {
		t.Fatal(err)
	}

	subscribed := make(chan struct{}, 1)
	publications := make(chan []byte, 8)
	subscriptionErrors := make(chan error, 1)

	subscription.OnSubscribed(
		func(_ centrifugeclient.SubscribedEvent) {
			select {
			case subscribed <- struct{}{}:
			default:
			}
		},
	)

	subscription.OnError(
		func(event centrifugeclient.SubscriptionErrorEvent) {
			select {
			case subscriptionErrors <- event.Error:
			default:
			}
		},
	)

	subscription.OnPublication(
		func(event centrifugeclient.PublicationEvent) {
			select {
			case publications <- bytes.Clone(event.Data):
			default:
			}
		},
	)

	if err := subscription.Subscribe(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-subscribed:
	case err := <-subscriptionErrors:
		t.Fatalf("subscription failed: %v", err)
	case <-ctx.Done():
		t.Fatal("workspace subscription timed out")
	}

	t.Run("receives project creation event", func(t *testing.T) {
		data := realtimeProjectRequest(
			t,
			workspace.ID,
			"websocket-project",
		)

		reply, err := ownerClient.RPC(
			ctx,
			"project.create",
			data,
		)
		if err != nil {
			t.Fatal(err)
		}

		var result projects.Summary

		if err := json.Unmarshal(
			reply.Data,
			&result,
		); err != nil {
			t.Fatal(err)
		}

		if result.Slug != "websocket-project" {
			t.Errorf("unexpected project: %s", result.Slug)
		}

		select {
		case data := <-publications:
			var event realtime.WorkspaceEvent

			if err := json.Unmarshal(
				data,
				&event,
			); err != nil {
				t.Fatal(err)
			}

			if event.Type != realtime.EventProjectCreated {
				t.Errorf(
					"unexpected event type: %s",
					event.Type,
				)
			}

		case <-ctx.Done():
			t.Fatal("project creation event was not received")
		}
	})

	t.Run("viewer can reload updated project list", func(t *testing.T) {
		request, err := json.Marshal(
			listProjectsRequest{
				WorkspaceID: workspace.ID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}

		reply, err := viewerClient.RPC(
			ctx,
			"project.list",
			request,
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

		if result.Projects[0].Slug != "websocket-project" {
			t.Error("unexpected project returned")
		}
	})

	t.Run("rejects client publication", func(t *testing.T) {
		_, err := viewerClient.Publish(
			ctx,
			channel,
			[]byte(`{"type":"project.created"}`),
		)

		requireWebSocketErrorCode(
			t,
			err,
			centrifuge.ErrorPermissionDenied.Code,
		)
	})

	t.Run("rejects foreign workspace subscription", func(t *testing.T) {
		foreignChannel := realtime.WorkspaceChannel(
			foreignWorkspace.ID,
		)

		sub, err := viewerClient.NewSubscription(
			foreignChannel,
		)
		if err != nil {
			t.Fatal(err)
		}

		accepted := make(chan struct{}, 1)
		rejected := make(
			chan centrifugeclient.UnsubscribedEvent,
			1,
		)

		sub.OnSubscribed(
			func(_ centrifugeclient.SubscribedEvent) {
				select {
				case accepted <- struct{}{}:
				default:
				}
			},
		)

		sub.OnUnsubscribed(
			func(event centrifugeclient.UnsubscribedEvent) {
				select {
				case rejected <- event:
				default:
				}
			},
		)

		if err := sub.Subscribe(); err != nil {
			t.Fatal(err)
		}

		select {
		case <-accepted:
			t.Fatal("foreign workspace subscription was accepted")

		case event := <-rejected:
			if event.Code != centrifuge.ErrorPermissionDenied.Code {
				t.Errorf(
					"unexpected unsubscribe code: %d",
					event.Code,
				)
			}

		case <-ctx.Done():
			t.Fatal("foreign subscription rejection timed out")
		}
	})
}

func connectWebSocketTestClient(
	t *testing.T,
	ctx context.Context,
	endpoint string,
	cookieName string,
	token string,
) *centrifugeclient.Client {
	t.Helper()

	cookie := http.Cookie{
		Name:  cookieName,
		Value: token,
	}

	header := make(http.Header)

	header.Set("Cookie", cookie.String())

	client := centrifugeclient.NewJsonClient(
		endpoint,
		centrifugeclient.Config{
			Header: header,
		},
	)

	t.Cleanup(client.Close)

	connected := make(chan struct{}, 1)
	connectionErrors := make(chan error, 1)

	client.OnConnected(
		func(_ centrifugeclient.ConnectedEvent) {
			select {
			case connected <- struct{}{}:
			default:
			}
		},
	)

	client.OnError(
		func(event centrifugeclient.ErrorEvent) {
			select {
			case connectionErrors <- event.Error:
			default:
			}
		},
	)

	if err := client.Connect(); err != nil {
		t.Fatal(err)
	}

	select {
	case <-connected:
	case err := <-connectionErrors:
		t.Fatalf("websocket connection failed: %v", err)
	case <-ctx.Done():
		t.Fatal("websocket connection timed out")
	}

	return client
}

func requireWebSocketErrorCode(
	t *testing.T,
	err error,
	expected uint32,
) {
	t.Helper()

	if err == nil {
		t.Fatalf("expected RPC error code %d, got nil", expected)
	}

	var protocolError centrifugeclient.Error

	if errors.As(err, &protocolError) {
		if protocolError.Code != expected {
			t.Errorf(
				"expected error code %d, got %d",
				expected,
				protocolError.Code,
			)
		}

		return
	}

	var protocolErrorPointer *centrifugeclient.Error

	if errors.As(err, &protocolErrorPointer) {
		if protocolErrorPointer.Code != expected {
			t.Errorf(
				"expected error code %d, got %d",
				expected,
				protocolErrorPointer.Code,
			)
		}

		return
	}

	t.Fatalf(
		"expected Centrifuge protocol error, got %T: %v",
		err,
		err,
	)
}
