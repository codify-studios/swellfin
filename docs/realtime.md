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

Project and environment operations do not require additional WebSocket
connections or resource-specific subscriptions.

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
| `project.list` | List active or archived projects belonging to a workspace. |
| `project.get` | Retrieve metadata for an active or archived project. |
| `project.create` | Create an active project within a workspace. |
| `project.update` | Update active project metadata. |
| `project.archive` | Archive an active project. |
| `project.restore` | Restore an archived project. |
| `project.delete` | Permanently delete an archived project without environments. |

Project read operations are available to all workspace roles.

Project creation and updates require the owner, admin or member role.

Project archival and restoration require the owner or admin role.

Archived projects cannot be edited until restored. Permanent project
deletion requires the owner role, exact slug confirmation and no
remaining environments.

Currently supported environment methods:

| Method | Description |
| --- | --- |
| `environment.list` | List active or archived environments within a project. |
| `environment.get` | Retrieve environment metadata. |
| `environment.create` | Create an active environment. |
| `environment.update` | Update active environment metadata. |
| `environment.archive` | Archive an environment. |
| `environment.restore` | Restore an environment. |
| `environment.delete` | Permanently delete an archived environment. |

All environment RPC operations validate the workspace and project
scope. Environment reads are available to all workspace roles.
Creation and updates require owner, admin or member; archive and
restore require owner or admin; deletion requires owner and exact
slug confirmation. All mutations require an active parent project.

The backend enforces workspace boundaries independently of frontend
navigation and visibility.

RPC responses are sent to the requesting client. Workspace publications
notify subscribed clients, including the requesting client if subscribed,
that application state may have changed.

See [Project Lifecycle](project-lifecycle.md) and
[Environment Lifecycle](environment-lifecycle.md) for lifecycle
rules and request structures.

## Event delivery

Workspace events notify clients that authoritative application state
may have changed.

Currently supported events:

| Event | Description |
| --- | --- |
| `project.created` | A project was successfully created. |
| `project.updated` | Active project metadata was successfully modified. |
| `project.archived` | An active project was successfully archived. |
| `project.restored` | An archived project was successfully restored. |
| `project.deleted` | An archived project was permanently deleted. |
| `environment.created` | An environment was successfully created. |
| `environment.updated` | Active environment metadata was modified. |
| `environment.archived` | An environment was archived. |
| `environment.restored` | An environment was restored. |
| `environment.deleted` | An archived environment was permanently deleted. |

Events contain an event type rather than complete resource data.

Example publication payload:

```json
{
  "type": "project.archived"
}
```

Mutations are committed to PostgreSQL before realtime notifications
are published.

Required audit events are recorded within the same database transaction
as the associated mutation.

Publication failures are logged and do not roll back committed
application state.

Failed mutations, unchanged project or environment updates and
unchanged lifecycle requests do not publish workspace events.

## Client state synchronization

The web application uses TanStack Query for application state retrieved
through RPC.

Project query keys are scoped to the authenticated user and workspace.

Active and archived project lists use separate query keys.

Project detail queries additionally include the project identifier.

Environment query keys include the authenticated user, workspace
and parent project identifiers. Active and archived lists have
separate query keys.

After receiving any supported project notification, the client
invalidates project queries belonging to the affected workspace.

Affected queries include:

- Active project lists.
- Archived project lists.
- Project details.

Project archival, restoration and deletion notifications also
invalidate environment queries. Environment notifications invalidate
environment queries within the affected workspace without invalidating
project metadata queries.

Observed queries reload authoritative state through RPC.

Local project and environment mutation handling also invalidates
the affected queries.
This prevents the requesting client from depending exclusively on
realtime publication delivery.

Inactive queries remain subject to normal query cache invalidation
and refetch behavior.

The web application does not modify authoritative project
or environment state directly from realtime notification payloads.

Archived projects and their environments become read-only once the
updated project state is retrieved. Archived environments are also
read-only until restored.

The editing and lifecycle confirmation interfaces detect observed
changes to project or environment metadata or lifecycle state while
a dialog is open and prevent submission of an outdated form or
confirmation.

Full optimistic concurrency control using a client-provided resource
version is not currently implemented.

Local mutation handling and realtime notifications can both trigger
query invalidation. This may result in additional RPC requests.

## Reconnection and recovery

Clients invalidate project and environment queries after subscribing,
including after reconnecting to a different backend instance.

Realtime notifications invalidate the corresponding cached queries.

A durable event history, guaranteed event delivery and transactional
outbox are not currently implemented.

Missed notifications are recovered through state synchronization rather
than replaying individual events.

## Structured Logging

RPC requests receive server-generated request IDs.

Structured logs associated with project and environment mutations and
subsequent workspace publications use the same request ID.

This enables correlation between:

- RPC execution
- Project and environment mutations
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
- Cross-node delivery of project archival events.
- Cross-node delivery of project restoration events.
- Retrieval of active and archived project lists through another node.
- Retrieval of updated lifecycle state through another node.
- Absence of publications for unchanged project metadata.
- Absence of publications for unchanged lifecycle requests.
- Rejection of unauthorized project mutations.
- Persistence of successful project mutation audit events.
- Preservation of committed project state when publication fails.
- Cross-node delivery of environment lifecycle and metadata events.
- Retrieval of updated environment lists through another node.
- Workspace isolation for environment notifications.
- Absence of publications for rejected or unchanged environment mutations.
- Preservation of committed environment state when publication fails.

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
- Optimization of overlapping client query invalidations.
