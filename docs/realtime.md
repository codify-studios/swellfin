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

## Authorization

The backend validates the session and connected user identity for each
RPC request.

Workspace-specific operations additionally enforce membership and
role-based permissions.

WebSocket connections and subscriptions are periodically revalidated
by the server.

The configured refresh interval is 30 seconds. This interval is not a
guaranteed upper bound for revocation latency. Distributed integration
tests observed subscription revocation after approximately 67 to 70
seconds.

After membership revocation, session expiration or logout:

- Subsequent protected RPC requests are rejected.
- Existing connections or subscriptions are invalidated during
  server-side revalidation.
- Unauthorized attempts to subscribe again are rejected.

Immediate distributed invalidation of existing subscriptions is not
implemented yet.

Workspace notifications must not contain confidential application data.

## Event delivery

Workspace events notify clients that authoritative application state
may have changed.

Currently supported events:

| Event | Description |
| --- | --- |
| project.created | A project was successfully created. |

Events contain an event type rather than complete resource data.

Mutations are committed to PostgreSQL before realtime notifications
are published.

Required audit events are recorded within the same database transaction
as the associated mutation.

Publication failures are logged and do not roll back committed
application state.

## Reconnection and recovery

Clients reload authoritative application state after subscribing,
including after reconnecting to a different backend instance.

Realtime notifications invalidate the corresponding cached queries.

A durable event history, guaranteed event delivery and transactional
outbox are not currently implemented.

Missed notifications are recovered through state synchronization rather
than replaying individual events.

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

Use dedicated test infrastructure and configure:

- SWELLFIN_TEST_DATABASE_URL
- SWELLFIN_TEST_VALKEY_URL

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
