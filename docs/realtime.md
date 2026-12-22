# Realtime Architecture

## Overview

swellfin uses Centrifuge for bidirectional communication over WebSocket.
Valkey provides the shared broker and session storage required for
distributed backend instances.

HTTP is used for authentication and health endpoints. Application RPC
and realtime workspace notifications use the WebSocket connection.

## Distributed architecture

Multiple backend instances share the same PostgreSQL database and Valkey
infrastructure.

- PostgreSQL stores authoritative application state and audit events.
- Valkey stores sessions and distributes realtime publications.
- Centrifuge manages WebSocket connections, RPC and subscriptions.
- Clients can reconnect to a different backend instance.

## Workspace channels

Workspace notifications are published to channels using the following
format:

```text
workspace:<workspace-id>
```

Channel identifiers must contain a valid canonical workspace UUID.

Subscriptions require an authenticated session and an existing
workspace membership. All workspace roles may receive notifications.

Clients cannot publish directly to workspace channels.

The web application maintains a workspace subscription for the
currently active workspace.

Individual project operations do not require additional WebSocket
connections or project-specific subscriptions.

## Authorization

The backend validates the session and connected user identity for each
RPC request.

Workspace-specific operations additionally enforce membership and
role-based permissions.

WebSocket connections and subscriptions are periodically revalidated
by the server.

The configured refresh interval is 30 seconds. This interval is not a
guaranteed upper bound for revocation latency. Distributed integration
tests observed subscription revocation after approximately 65 to 71
seconds.

After membership revocation, session expiration or logout:

- Subsequent protected RPC requests are rejected.
- Existing connections or subscriptions are invalidated during
  server-side revalidation.
- Unauthorized attempts to subscribe again are rejected.

Immediate distributed invalidation of existing subscriptions is not
implemented yet.

Workspace notifications must not contain confidential application data.

## Application RPC

Application RPC methods retrieve or mutate authoritative application
state.

Currently supported project methods:

| Method | Description |
| --- | --- |
| `project.list` | List projects belonging to a workspace. |
| `project.get` | Retrieve project metadata. |
| `project.create` | Create a project within a workspace. |
| `project.update` | Update existing project metadata. |

Project read operations are available to all workspace roles.

Project creation and updates require the owner, admin or member role.

The backend enforces workspace boundaries independently of frontend
navigation and visibility.

RPC responses are sent to the requesting client. Workspace publications
notify other subscribed clients that application state may have changed.

## Event delivery

Workspace events notify clients that authoritative application state
may have changed.

Currently supported events:

| Event | Description |
| --- | --- |
| `project.created` | A project was successfully created. |
| `project.updated` | Existing project metadata was successfully modified. |

Events contain an event type rather than complete resource data.

Example publication payload:

```json
{
  "type": "project.updated"
}
```

Mutations are committed to PostgreSQL before realtime notifications
are published.

Required audit events are recorded within the same database transaction
as the associated mutation.

Publication failures are logged and do not roll back committed
application state.

Failed mutations and unchanged project updates do not publish workspace
events.

## Client state synchronization

The web application uses TanStack Query for application state retrieved
through RPC.

Project query keys are scoped to the authenticated user and workspace.

Project detail queries additionally include the project identifier.

After receiving a `project.created` or `project.updated` notification,
the client invalidates project queries belonging to the affected
workspace.

Active project list and detail queries reload authoritative state
through RPC.

Successful local project updates also invalidate the affected queries.
This prevents the requesting client from depending exclusively on
realtime publication delivery.

Inactive queries remain subject to normal query cache invalidation
and refetch behavior.

The editing interface detects observed changes to project metadata
while a form is open and prevents submission of an outdated form.

Full optimistic concurrency control using a client-provided resource
version is not currently implemented.

## Reconnection and recovery

Clients reload authoritative application state after subscribing,
including after reconnecting to a different backend instance.

Realtime notifications invalidate the corresponding cached queries.

A durable event history, guaranteed event delivery and transactional
outbox are not currently implemented.

Missed notifications are recovered through state synchronization rather
than replaying individual events.

## Structured Logging

RPC requests receive server-generated request IDs.

Structured logs associated with project mutations and subsequent
workspace publications use the same request ID.

This enables correlation between:

- RPC execution
- Project mutations
- Persisted audit events
- Realtime publication attempts

Request IDs are used for diagnostics and audit correlation, not for
authorization.

## Integration tests

All automated tests are implemented in Go.

Distributed realtime integration tests start two backend instances
using the production realtime initialization and shared PostgreSQL
and Valkey infrastructure.

The tests cover:

- Bidirectional cross-node event publication.
- Cross-node workspace isolation.
- Reconnection to another backend instance.
- Recovery of changes missed while disconnected.
- Workspace membership revocation.
- Cross-node logout.
- Session expiration through Valkey TTL.
- Server-side connection and subscription revalidation.
- Continued delivery to authorized subscriptions.
- Cross-node delivery of project update events.
- Retrieval of updated project metadata through another node.
- Retrieval of updated project lists through another node.
- Absence of publications for unchanged project metadata.
- Rejection of unauthorized project updates.
- Persistence of successful project update audit events.

Use dedicated test infrastructure and configure:

- `SWELLFIN_TEST_DATABASE_URL`
- `SWELLFIN_TEST_VALKEY_URL`

Run from the repository root:

```bash
go test -count=1 -v ./internal/transport/rpc -run '^TestDistributed'
```

The authorization refresh test uses the production refresh interval
and therefore takes longer than ordinary unit tests.

## Future improvements

- Immediate distributed subscription invalidation.
- Durable event delivery where required.
- Realtime connection and broker metrics.
- Subscription limits and operational monitoring.
- Resource version-based optimistic concurrency control.
