package rpc

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/centrifugal/centrifuge"
	centrifugeclient "github.com/centrifugal/centrifuge-go"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/workspacemembership"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

type refreshTestConnection struct {
	client      *centrifugeclient.Client
	connections atomic.Int32
	transitions chan uint32
}

func connectRefreshTestClient(
	t *testing.T,
	ctx context.Context,
	node *distributedTestNode,
	token string,
) *refreshTestConnection {
	t.Helper()

	cookie := http.Cookie{
		Name:  node.sessions.Cookie.Name,
		Value: token,
	}

	header := make(http.Header)

	header.Set("Cookie", cookie.String())

	client := centrifugeclient.NewJsonClient(
		node.endpoint,
		centrifugeclient.Config{
			Header: header,
		},
	)

	connection := &refreshTestConnection{
		client:      client,
		transitions: make(chan uint32, 16),
	}

	t.Cleanup(client.Close)

	connected := make(chan struct{}, 1)
	connectionErrors := make(chan error, 1)

	client.OnConnected(
		func(_ centrifugeclient.ConnectedEvent) {
			connection.connections.Add(1)

			select {
			case connected <- struct{}{}:
			default:
			}
		},
	)

	client.OnConnecting(
		func(event centrifugeclient.ConnectingEvent) {
			// Ignore the initial connection attempt.
			if connection.connections.Load() == 0 {
				return
			}

			select {
			case connection.transitions <- event.Code:
			default:
			}
		},
	)

	client.OnDisconnected(
		func(event centrifugeclient.DisconnectedEvent) {
			if connection.connections.Load() == 0 {
				return
			}

			select {
			case connection.transitions <- event.Code:
			default:
			}
		},
	)

	client.OnError(
		func(event centrifugeclient.ErrorEvent) {
			if connection.connections.Load() != 0 {
				return
			}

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

	return connection
}

func (c *refreshTestConnection) requireExpired(
	t *testing.T,
	ctx context.Context,
) {
	t.Helper()

	select {
	case code := <-c.transitions:
		switch code {
		case centrifuge.DisconnectExpired.Code:
			return

		case centrifuge.DisconnectSubExpired.Code:
			return

		default:
			t.Fatalf(
				"unexpected disconnect reason: %d",
				code,
			)
		}

	case <-ctx.Done():
		t.Fatal("expired connection was not terminated")
	}
}

func (c *refreshTestConnection) requireUninterrupted(
	t *testing.T,
) {
	t.Helper()

	if c.connections.Load() != 1 {
		t.Fatal("authorized connection had to reconnect")
	}

	select {
	case code := <-c.transitions:
		t.Fatalf(
			"authorized connection was interrupted: %d",
			code,
		)

	default:
	}
}

func requireDistributedHTTPStatus(
	t *testing.T,
	ctx context.Context,
	node *distributedTestNode,
	method string,
	path string,
	token string,
	expected int,
) http.Header {
	t.Helper()

	request, err := http.NewRequestWithContext(
		ctx,
		method,
		node.httpURL+path,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	request.AddCookie(&http.Cookie{
		Name:  node.sessions.Cookie.Name,
		Value: token,
	})

	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	defer response.Body.Close()

	if response.StatusCode != expected {
		t.Fatalf(
			"expected HTTP %d for %s, got %d",
			expected,
			path,
			response.StatusCode,
		)
	}

	return response.Header.Clone()
}

func shortenDistributedSessionTTL(
	t *testing.T,
	node *distributedTestNode,
	token string,
) {
	t.Helper()

	data, found, err := node.sessions.Store.Find(token)
	if err != nil {
		t.Fatal(err)
	}

	if !found {
		t.Fatal("test session does not exist")
	}

	// Simulate natural session expiration using an actual
	// Valkey TTL instead of deleting the session manually.
	err = node.sessions.Store.Commit(
		token,
		data,
		time.Now().Add(2*time.Second),
	)
	if err != nil {
		t.Fatal(err)
	}
}

func waitForDistributedSessionExpiration(
	t *testing.T,
	parent context.Context,
	node *distributedTestNode,
	token string,
) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		parent,
		10*time.Second,
	)
	defer cancel()

	ticker := time.NewTicker(
		50 * time.Millisecond,
	)
	defer ticker.Stop()

	for {
		_, found, err := node.sessions.Store.Find(token)
		if err != nil {
			t.Fatal(err)
		}

		if !found {
			return
		}

		select {
		case <-ticker.C:

		case <-ctx.Done():
			t.Fatal("session did not expire in Valkey")
		}
	}
}

func requireRevokedProjectAccess(
	t *testing.T,
	ctx context.Context,
	client *centrifugeclient.Client,
	workspaceID uuid.UUID,
	expected uint32,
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

	_, err = client.RPC(
		ctx,
		"project.list",
		request,
	)

	requireWebSocketErrorCode(
		t,
		err,
		expected,
	)
}

func requireRevokedSubscriptionsSilent(
	t *testing.T,
	ctx context.Context,
	subscriptions ...*distributedSubscription,
) {
	t.Helper()

	// Observe all revoked subscriptions within the same
	// bounded window.
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	check := func() {
		for _, subscription := range subscriptions {
			select {
			case <-subscription.publications:
				t.Fatal("revoked subscription received a publication")

			case <-subscription.subscribed:
				t.Fatal("revoked subscription became active again")

			default:
			}
		}
	}

	for {
		check()

		select {
		case <-ticker.C:

		case <-timer.C:
			check()
			return

		case <-ctx.Done():
			t.Fatal("revoked subscription check timed out")
		}
	}
}

func waitForRefreshInterval(
	t *testing.T,
	ctx context.Context,
	subscribedAt time.Time,
) {
	t.Helper()

	// Use the original production refresh interval.
	// Add a small scheduling margin for the server timer.
	target := subscribedAt.Add(
		refreshInterval + 3*time.Second,
	)

	remaining := time.Until(target)

	if remaining <= 0 {
		return
	}

	timer := time.NewTimer(remaining)
	defer timer.Stop()

	select {
	case <-timer.C:

	case <-ctx.Done():
		t.Fatal("refresh interval timed out")
	}
}

func TestDistributedAuthorizationRefresh(t *testing.T) {
	databaseURL, valkeyURL := distributedTestURLs(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Second,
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

	activeViewer := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	revokedViewer := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	loggedOutViewer := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	expiredViewer := createRPCUser(
		t,
		ctx,
		nodeA.client,
		passwordHash,
	)

	// Logout events are global and are therefore not removed
	// by the workspace fixture cleanup.
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cleanupCancel()

		_, err := nodeA.client.AuditEvent.Delete().
			Where(
				auditevent.ActorIDEQ(loggedOutViewer.ID),
				auditevent.ActionEQ(
					string(audit.ActionAuthLogout),
				),
			).
			Exec(cleanupCtx)
		if err != nil {
			t.Errorf("delete logout audit event: %v", err)
		}
	})

	workspace := createRPCWorkspace(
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

	for _, userID := range []uuid.UUID{
		activeViewer.ID,
		revokedViewer.ID,
		loggedOutViewer.ID,
		expiredViewer.ID,
	} {
		createRPCMembership(
			t,
			ctx,
			nodeA.client,
			userID,
			workspace.ID,
			workspacemembership.RoleViewer,
		)
	}

	ownerToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		owner.ID,
	)

	activeToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		activeViewer.ID,
	)

	revokedToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		revokedViewer.ID,
	)

	loggedOutToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		loggedOutViewer.ID,
	)

	expiredToken := createDistributedSession(
		t,
		ctx,
		nodeA.sessions,
		expiredViewer.ID,
	)

	ownerClient := connectWebSocketTestClient(
		t,
		ctx,
		nodeA.endpoint,
		nodeA.sessions.Cookie.Name,
		ownerToken,
	)

	activeConnection := connectRefreshTestClient(
		t,
		ctx,
		nodeB,
		activeToken,
	)

	revokedConnection := connectRefreshTestClient(
		t,
		ctx,
		nodeB,
		revokedToken,
	)

	loggedOutConnection := connectRefreshTestClient(
		t,
		ctx,
		nodeB,
		loggedOutToken,
	)

	expiredConnection := connectRefreshTestClient(
		t,
		ctx,
		nodeB,
		expiredToken,
	)

	activeEvents := newDistributedSubscription(
		t,
		activeConnection.client,
		workspace.ID,
	)

	activeEvents.requireSubscribed(t, ctx)

	activeSubscribedAt := time.Now()

	revokedEvents := newDistributedSubscription(
		t,
		revokedConnection.client,
		workspace.ID,
	)

	revokedEvents.requireSubscribed(t, ctx)

	loggedOutEvents := newDistributedSubscription(
		t,
		loggedOutConnection.client,
		workspace.ID,
	)

	loggedOutEvents.requireSubscribed(t, ctx)

	expiredEvents := newDistributedSubscription(
		t,
		expiredConnection.client,
		workspace.ID,
	)

	expiredEvents.requireSubscribed(t, ctx)

	t.Log("verifying initial subscriptions on node B")

	createDistributedProject(
		t,
		ctx,
		ownerClient,
		workspace.ID,
		"before-refresh",
	)

	activeEvents.requireProjectEvent(t, ctx)
	revokedEvents.requireProjectEvent(t, ctx)
	loggedOutEvents.requireProjectEvent(t, ctx)
	expiredEvents.requireProjectEvent(t, ctx)

	t.Log("revoking workspace membership on node A")

	deleted, err := nodeA.client.WorkspaceMembership.Delete().
		Where(
			workspacemembership.UserIDEQ(revokedViewer.ID),
			workspacemembership.WorkspaceIDEQ(workspace.ID),
		).
		Exec(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if deleted != 1 {
		t.Fatalf(
			"expected one revoked membership, got %d",
			deleted,
		)
	}

	// RPC authorization must fail immediately, even before
	// the scheduled subscription refresh.
	requireRevokedProjectAccess(
		t,
		ctx,
		revokedConnection.client,
		workspace.ID,
		centrifuge.ErrorPermissionDenied.Code,
	)

	t.Log("logging out a node B client through node A")

	logoutHeaders := requireDistributedHTTPStatus(
		t,
		ctx,
		nodeA,
		http.MethodPost,
		"/api/auth/logout",
		loggedOutToken,
		http.StatusNoContent,
	)

	requestID, err := uuid.Parse(
		logoutHeaders.Get("X-Request-ID"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if requestID == uuid.Nil {
		t.Fatal("logout request ID is empty")
	}

	logoutAudit, err := nodeB.client.AuditEvent.Query().
		Where(
			auditevent.RequestIDEQ(requestID),
			auditevent.ActionEQ(
				string(audit.ActionAuthLogout),
			),
			auditevent.ActorIDEQ(loggedOutViewer.ID),
		).
		Only(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if logoutAudit.Outcome != auditevent.OutcomeSuccess ||
		logoutAudit.WorkspaceID != nil {
		t.Fatal("unexpected logout audit event")
	}

	requireDistributedHTTPStatus(
		t,
		ctx,
		nodeB,
		http.MethodGet,
		"/api/auth/me",
		loggedOutToken,
		http.StatusUnauthorized,
	)

	requireRevokedProjectAccess(
		t,
		ctx,
		loggedOutConnection.client,
		workspace.ID,
		centrifuge.ErrorUnauthorized.Code,
	)

	t.Log("expiring an active session through Valkey TTL")

	shortenDistributedSessionTTL(
		t,
		nodeA,
		expiredToken,
	)

	waitForDistributedSessionExpiration(
		t,
		ctx,
		nodeB,
		expiredToken,
	)

	requireDistributedHTTPStatus(
		t,
		ctx,
		nodeA,
		http.MethodGet,
		"/api/auth/me",
		expiredToken,
		http.StatusUnauthorized,
	)

	requireRevokedProjectAccess(
		t,
		ctx,
		expiredConnection.client,
		workspace.ID,
		centrifuge.ErrorUnauthorized.Code,
	)

	t.Log("waiting for server-side connection and subscription refresh")

	// Both sessions are invalid. The active websocket
	// connections must be terminated by server-side refresh.
	loggedOutConnection.requireExpired(t, ctx)
	expiredConnection.requireExpired(t, ctx)

	// The membership has been removed. The client must lose
	// its subscription and automatic resubscription must fail.
	revokedEvents.requirePermissionDenied(t, ctx)

	t.Log("verifying revoked clients cannot regain access")

	requireDistributedHTTPStatus(
		t,
		ctx,
		nodeA,
		http.MethodGet,
		"/ws",
		loggedOutToken,
		http.StatusUnauthorized,
	)

	requireDistributedHTTPStatus(
		t,
		ctx,
		nodeB,
		http.MethodGet,
		"/ws",
		expiredToken,
		http.StatusUnauthorized,
	)

	requireRevokedProjectAccess(
		t,
		ctx,
		revokedConnection.client,
		workspace.ID,
		centrifuge.ErrorPermissionDenied.Code,
	)

	// The revoked user's login session is still valid.
	// Only workspace membership was removed.
	requireDistributedHTTPStatus(
		t,
		ctx,
		nodeA,
		http.MethodGet,
		"/api/auth/me",
		revokedToken,
		http.StatusOK,
	)

	t.Log("verifying authorized subscriptions survive refresh")

	waitForRefreshInterval(
		t,
		ctx,
		activeSubscribedAt,
	)

	activeConnection.requireUninterrupted(t)

	select {
	case <-activeEvents.subscribed:
		t.Fatal("authorized subscription had to resubscribe")

	default:
	}

	createDistributedProject(
		t,
		ctx,
		ownerClient,
		workspace.ID,
		"after-refresh",
	)

	activeEvents.requireProjectEvent(t, ctx)

	requireDistributedProjects(
		t,
		ctx,
		activeConnection.client,
		workspace.ID,
		"before-refresh",
		"after-refresh",
	)

	requireRevokedSubscriptionsSilent(
		t,
		ctx,
		revokedEvents,
		loggedOutEvents,
		expiredEvents,
	)

	activeConnection.requireUninterrupted(t)

	if loggedOutConnection.connections.Load() != 1 {
		t.Fatal("logged-out connection regained access")
	}

	if expiredConnection.connections.Load() != 1 {
		t.Fatal("expired connection regained access")
	}
}
