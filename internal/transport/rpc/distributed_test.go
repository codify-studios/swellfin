package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/centrifugal/centrifuge"
	centrifugeclient "github.com/centrifugal/centrifuge-go"
	"github.com/google/uuid"
	"github.com/valkey-io/valkey-go"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/security"
	"github.com/codify-studios/swellfin/internal/platform/session"
	httptransport "github.com/codify-studios/swellfin/internal/transport/http"
)

type distributedTestNode struct {
	client   *ent.Client
	router   *Router
	sessions *scs.SessionManager
	endpoint string
	httpURL  string
}

func distributedTestURLs(
	t *testing.T,
) (string, string) {
	t.Helper()

	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	valkeyURL := os.Getenv("SWELLFIN_TEST_VALKEY_URL")

	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	if valkeyURL == "" {
		t.Skip("SWELLFIN_TEST_VALKEY_URL is not set")
	}

	parsedURL, err := url.Parse(databaseURL)
	if err != nil || parsedURL.Path != "/swellfin_test" {
		t.Fatal("distributed tests require swellfin_test")
	}

	return databaseURL, valkeyURL
}

func newDistributedTestNode(
	t *testing.T,
	ctx context.Context,
	databaseURL string,
	valkeyURL string,
	configure ...func(*Router, *ent.Client),
) *distributedTestNode {
	t.Helper()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	options, err := valkey.ParseURL(valkeyURL)
	if err != nil {
		t.Fatal(err)
	}

	cacheClient, err := valkey.NewClient(options)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(cacheClient.Close)

	sessions := session.New(
		cacheClient,
		false,
	)

	authService, err := auth.NewService(store.Client)
	if err != nil {
		t.Fatal(err)
	}

	workspaceService := workspaces.NewService(
		store.Client,
	)

	projectService := projects.NewService(
		store.Client,
		workspaceService,
	)

	auditService := audit.NewService(
		store.Client,
	)

	router := NewRouter(
		authService,
		sessions,
		workspaceService,
		projectService,
		environments.NewService(
			store.Client,
			workspaceService,
		),
		targets.NewService(
			store.Client,
			workspaceService,
		),
	)

	for _, configureRouter := range configure {
		configureRouter(router, store.Client)
	}

	realtimeService, err := realtime.Start(
		valkeyURL,
		router.Register,
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := realtimeService.Close(shutdownCtx); err != nil {
			t.Errorf("shutdown realtime service: %v", err)
		}
	})

	authHandler := httptransport.NewAuthHandler(
		authService,
		sessions,
		auditService,
	)

	handler := httptransport.NewRouter(
		func(context.Context) error {
			return nil
		},
		router.Authenticate(
			realtimeService.Handler(),
		),
		authHandler,
	)

	server := httptest.NewServer(handler)

	t.Cleanup(server.Close)

	endpoint := "ws" +
		strings.TrimPrefix(server.URL, "http") +
		"/ws"

	return &distributedTestNode{
		client:   store.Client,
		router:   router,
		sessions: sessions,
		endpoint: endpoint,
		httpURL:  server.URL,
	}
}

func createDistributedSession(
	t *testing.T,
	ctx context.Context,
	sessions *scs.SessionManager,
	userID uuid.UUID,
) string {
	t.Helper()

	sessionCtx := createRPCSession(
		t,
		ctx,
		sessions,
		userID,
	)

	token := sessionToken(sessionCtx)

	if token == "" {
		t.Fatal("session token is missing")
	}

	t.Cleanup(func() {
		if err := sessions.Store.Delete(token); err != nil {
			t.Errorf("delete test session: %v", err)
		}
	})

	return token
}

type distributedSubscription struct {
	subscribed   chan struct{}
	unsubscribed chan centrifugeclient.UnsubscribedEvent
	publications chan []byte
	errors       chan error
}

func newDistributedSubscription(
	t *testing.T,
	client *centrifugeclient.Client,
	workspaceID uuid.UUID,
) *distributedSubscription {
	t.Helper()

	return newDistributedChannelSubscription(
		t,
		client,
		realtime.WorkspaceChannel(workspaceID),
	)
}

func newDistributedChannelSubscription(
	t *testing.T,
	client *centrifugeclient.Client,
	channel string,
) *distributedSubscription {
	t.Helper()

	sub, err := client.NewSubscription(channel)
	if err != nil {
		t.Fatal(err)
	}

	events := &distributedSubscription{
		subscribed:   make(chan struct{}, 4),
		unsubscribed: make(chan centrifugeclient.UnsubscribedEvent, 4),
		publications: make(chan []byte, 16),
		errors:       make(chan error, 4),
	}

	sub.OnSubscribed(
		func(_ centrifugeclient.SubscribedEvent) {
			select {
			case events.subscribed <- struct{}{}:
			default:
			}
		},
	)

	sub.OnUnsubscribed(
		func(event centrifugeclient.UnsubscribedEvent) {
			select {
			case events.unsubscribed <- event:
			default:
			}
		},
	)

	sub.OnPublication(
		func(event centrifugeclient.PublicationEvent) {
			select {
			case events.publications <- bytes.Clone(event.Data):
			default:
			}
		},
	)

	sub.OnError(
		func(event centrifugeclient.SubscriptionErrorEvent) {
			select {
			case events.errors <- event.Error:
			default:
			}
		},
	)

	if err := sub.Subscribe(); err != nil {
		t.Fatal(err)
	}

	return events
}

func (s *distributedSubscription) requireSubscribed(
	t *testing.T,
	ctx context.Context,
) {
	t.Helper()

	select {
	case <-s.subscribed:
		return

	case event := <-s.unsubscribed:
		t.Fatalf(
			"unexpected subscription rejection: %d",
			event.Code,
		)

	case err := <-s.errors:
		t.Fatalf("subscription failed: %v", err)

	case <-ctx.Done():
		t.Fatal("subscription timed out")
	}
}

func (s *distributedSubscription) requireProjectEvent(
	t *testing.T,
	ctx context.Context,
) {
	t.Helper()

	select {
	case data := <-s.publications:
		var event realtime.WorkspaceEvent

		if err := json.Unmarshal(
			data,
			&event,
		); err != nil {
			t.Fatal(err)
		}

		if event.Type != realtime.EventProjectCreated {
			t.Fatalf(
				"unexpected event type: %s",
				event.Type,
			)
		}

	case event := <-s.unsubscribed:
		t.Fatalf(
			"subscription ended unexpectedly: %d",
			event.Code,
		)

	case err := <-s.errors:
		t.Fatalf("subscription failed: %v", err)

	case <-ctx.Done():
		t.Fatal("project event was not received")
	}
}

func (s *distributedSubscription) requireNoPublication(
	t *testing.T,
	ctx context.Context,
) {
	t.Helper()

	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()

	select {
	case <-s.publications:
		t.Fatal("unexpected workspace publication")

	case event := <-s.unsubscribed:
		t.Fatalf(
			"subscription ended unexpectedly: %d",
			event.Code,
		)

	case err := <-s.errors:
		t.Fatalf("subscription failed: %v", err)

	case <-timer.C:
		return

	case <-ctx.Done():
		t.Fatal("publication isolation check timed out")
	}
}

func (s *distributedSubscription) requirePermissionDenied(
	t *testing.T,
	ctx context.Context,
) {
	t.Helper()

	select {
	case <-s.subscribed:
		t.Fatal("unauthorized subscription was accepted")

	case event := <-s.unsubscribed:
		if event.Code != centrifuge.ErrorPermissionDenied.Code {
			t.Fatalf(
				"expected permission denied, got %d",
				event.Code,
			)
		}

	case <-ctx.Done():
		t.Fatal("subscription rejection timed out")
	}
}

func createDistributedProject(
	t *testing.T,
	ctx context.Context,
	client *centrifugeclient.Client,
	workspaceID uuid.UUID,
	slug string,
) projects.Summary {
	t.Helper()

	reply, err := client.RPC(
		ctx,
		"project.create",
		realtimeProjectRequest(
			t,
			workspaceID,
			slug,
		),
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

	if result.ID == "" ||
		result.WorkspaceID != workspaceID.String() ||
		result.Slug != slug {
		t.Fatal("unexpected project creation result")
	}

	return result
}

func requireDistributedProjects(
	t *testing.T,
	ctx context.Context,
	client *centrifugeclient.Client,
	workspaceID uuid.UUID,
	expected ...string,
) {
	t.Helper()

	request, err := json.Marshal(
		listProjectsRequest{
			WorkspaceID: workspaceID,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	reply, err := client.RPC(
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

	if len(result.Projects) != len(expected) {
		t.Fatalf(
			"expected %d projects, got %d",
			len(expected),
			len(result.Projects),
		)
	}

	slugs := make(map[string]struct{})

	for _, project := range result.Projects {
		if project.WorkspaceID != workspaceID.String() {
			t.Fatal("foreign workspace project was returned")
		}

		slugs[project.Slug] = struct{}{}
	}

	for _, slug := range expected {
		if _, exists := slugs[slug]; !exists {
			t.Errorf("expected project %q is missing", slug)
		}
	}
}

func TestDistributedWorkspaceEvents(t *testing.T) {
	databaseURL, valkeyURL := distributedTestURLs(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		60*time.Second,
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

	if nodeA.endpoint == nodeB.endpoint {
		t.Fatal("expected independent server instances")
	}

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

	foreignViewer := createRPCUser(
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
		owner.ID,
		foreignWorkspace.ID,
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
		foreignViewer.ID,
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

	foreignToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		foreignViewer.ID,
	)

	// All sessions are created on node A. Clients connecting
	// to node B must load those sessions from shared Valkey.
	ownerA := connectWebSocketTestClient(
		t,
		ctx,
		nodeA.endpoint,
		nodeA.sessions.Cookie.Name,
		ownerToken,
	)

	viewerB := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		viewerToken,
	)

	foreignB := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		foreignToken,
	)

	viewerEvents := newDistributedSubscription(
		t,
		viewerB,
		workspace.ID,
	)

	viewerEvents.requireSubscribed(t, ctx)

	foreignEvents := newDistributedSubscription(
		t,
		foreignB,
		foreignWorkspace.ID,
	)

	foreignEvents.requireSubscribed(t, ctx)

	t.Log("verifying publication from node A to node B")

	createDistributedProject(
		t,
		ctx,
		ownerA,
		workspace.ID,
		"distributed-first",
	)

	viewerEvents.requireProjectEvent(t, ctx)
	foreignEvents.requireNoPublication(t, ctx)

	requireDistributedProjects(
		t,
		ctx,
		viewerB,
		workspace.ID,
		"distributed-first",
	)

	t.Log("verifying cross-node workspace isolation")

	deniedSubscription := newDistributedSubscription(
		t,
		viewerB,
		foreignWorkspace.ID,
	)

	deniedSubscription.requirePermissionDenied(t, ctx)

	createDistributedProject(
		t,
		ctx,
		ownerA,
		foreignWorkspace.ID,
		"foreign-project",
	)

	foreignEvents.requireProjectEvent(t, ctx)
	viewerEvents.requireNoPublication(t, ctx)

	requireDistributedProjects(
		t,
		ctx,
		foreignB,
		foreignWorkspace.ID,
		"foreign-project",
	)

	t.Log("creating a project while the viewer is disconnected")

	if err := viewerB.Disconnect(); err != nil {
		t.Fatal(err)
	}

	createDistributedProject(
		t,
		ctx,
		ownerA,
		workspace.ID,
		"distributed-missed",
	)

	t.Log("reconnecting the viewer to a different node")

	viewerA := connectWebSocketTestClient(
		t,
		ctx,
		nodeA.endpoint,
		nodeA.sessions.Cookie.Name,
		viewerToken,
	)

	reconnectedEvents := newDistributedSubscription(
		t,
		viewerA,
		workspace.ID,
	)

	reconnectedEvents.requireSubscribed(t, ctx)

	// Publications are notifications, not the authoritative
	// data source. Recover missed changes via RPC.
	requireDistributedProjects(
		t,
		ctx,
		viewerA,
		workspace.ID,
		"distributed-first",
		"distributed-missed",
	)

	// No publication history or automatic replay is configured.
	reconnectedEvents.requireNoPublication(t, ctx)

	t.Log("verifying publication from node B to node A")

	ownerB := connectWebSocketTestClient(
		t,
		ctx,
		nodeB.endpoint,
		nodeB.sessions.Cookie.Name,
		ownerToken,
	)

	createDistributedProject(
		t,
		ctx,
		ownerB,
		workspace.ID,
		"distributed-after-reconnect",
	)

	reconnectedEvents.requireProjectEvent(t, ctx)
	foreignEvents.requireNoPublication(t, ctx)

	requireDistributedProjects(
		t,
		ctx,
		viewerA,
		workspace.ID,
		"distributed-first",
		"distributed-missed",
		"distributed-after-reconnect",
	)
}
