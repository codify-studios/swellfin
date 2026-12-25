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

## Privileged secret channels

Secret notifications use a distinct channel on the existing connection:

```text
workspace-secrets:<workspace-id>
```

The workspace ID must be a canonical UUID. In addition to ordinary session
and workspace membership validation, the subscription requires the owner
or admin role. Members, viewers and users outside the workspace cannot
subscribe. Clients cannot publish to the channel. The ordinary workspace
channel never receives secret notifications.

The frontend subscribes for eligible users in the active workspace and
waits for subscription authorization before loading its secret metadata.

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

A downgrade from owner/admin to member/viewer immediately denies subsequent
protected secret RPCs and invalidates the privileged subscription at
server-side refresh; ordinary workspace access may remain authorized. The
secret distributed test observed revocation after about 55 seconds. This is
a measured result, not a latency guarantee.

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
| `project.delete` | Permanently delete an archived project without environments or directly associated secrets. |

Project read operations are available to all workspace roles.

Project creation and updates require the owner, admin or member role.

Project archival and restoration require the owner or admin role.

Archived projects cannot be edited until restored. Permanent project
deletion requires the owner role, exact slug confirmation and no
remaining environments or directly associated secrets.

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
| `environment.bindTarget` | Assign or replace an active deployment target for an active environment. |
| `environment.unbindTarget` | Remove the environment's target assignment. |

All environment RPC operations validate the workspace and project
scope. Environment reads are available to all workspace roles.
Creation and updates require owner, admin or member; archive and
restore require owner or admin; deletion requires owner and exact
slug confirmation and no directly associated secrets. All mutations require an active parent project.

Currently supported deployment target methods:

| Method | Description |
| --- | --- |
| `target.providers` | List the workspace's selectable provider kinds. |
| `target.list` | List active or archived workspace targets. |
| `target.get` | Retrieve deployment target metadata. |
| `target.create` | Register a Docker Engine or Podman target. |
| `target.update` | Update active target metadata; provider kind is immutable. |
| `target.archive` | Archive a target with no environment references. |
| `target.restore` | Restore an archived target. |

All workspace roles can read targets and their provider catalog.
Only owners and administrators may manage targets or environment
bindings. A binding requires a target in the same workspace and an
active project, environment and target. Unbinding requires an active
project and environment. These methods manage configuration only;
they do not contact hosts or execute deployments.

Currently supported secret methods:

| Method | Description |
| --- | --- |
| `secret.list` | List metadata in the exact requested scope. |
| `secret.get` | Retrieve secret metadata. |
| `secret.versions` | Retrieve metadata-only version history. |
| `secret.create` | Create a secret and its first encrypted version. |
| `secret.updateValue` | Append a new encrypted value version. |
| `secret.disable` | Disable a secret. |
| `secret.enable` | Enable a secret. |
| `secret.delete` | Permanently delete a disabled secret and its versions with exact name confirmation. |

Secret RPCs require owner/admin roles, except deletion requires owner.
Scope and parent ownership are validated for every operation. Mutations
require active project/environment parents where applicable. Value writes
accept canonical Base64 with a maximum decoded size of 64 KiB; the write
request limit is 96 KiB. Other RPC requests remain limited to 8 KiB. The
WebSocket message limit is 128 KiB. Secret values, ciphertext and key
material are never returned. See [Secret Management](secret-management.md).

The backend enforces workspace boundaries independently of frontend
navigation and visibility.

RPC responses are sent to the requesting client. Workspace publications
notify subscribed clients, including the requesting client if subscribed,
that application state may have changed.

See [Project Lifecycle](project-lifecycle.md) and
[Environment Lifecycle](environment-lifecycle.md) and [Deployment Targets](deployment-targets.md) for lifecycle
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
| `target.created` | A deployment target was registered. |
| `target.updated` | Active target metadata was modified. |
| `target.archived` | An unreferenced target was archived. |
| `target.restored` | An archived target was restored. |
| `environment.target.bound` | An environment target was assigned or replaced. |
| `environment.target.unbound` | An environment target assignment was removed. |

The privileged secret channel supports only `secret.changed`:

```json
{
  "type": "secret.changed"
}
```

A committed secret creation, value replacement, disable, enable or deletion
publishes the same generic invalidation. The payload does not contain IDs,
names, operation details, scope, version or secret material. Lifecycle
no-ops and rejected or rolled-back mutations do not publish. CLI-only
wrapping-key maintenance does not publish a value-change event.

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

Failed mutations, unchanged project, environment or target metadata
updates, unchanged lifecycle requests and unchanged environment
assignments do not publish workspace events.

## Client state synchronization

The web application uses TanStack Query for application state retrieved
through RPC.

Project query keys are scoped to the authenticated user and workspace.

Active and archived project lists use separate query keys.

Project detail queries additionally include the project identifier.

Environment query keys include the authenticated user, workspace
and parent project identifiers. Active and archived lists have
separate query keys.

Target query keys are scoped to the authenticated user and workspace,
with separate keys for active lists, archived lists, provider catalog
and details. Environment cards resolve assigned target metadata using
the workspace's active target list.

After receiving any supported project notification, the client
invalidates project queries belonging to the affected workspace.

Affected queries include:

- Active project lists.
- Archived project lists.
- Project details.

Project archival, restoration and deletion notifications also
invalidate environment and target queries. Environment notifications,
including binding changes, invalidate environment queries within the
affected workspace without invalidating project metadata queries.
Target notifications invalidate target queries, which also refresh the
metadata displayed for assigned targets on environment cards.

Secret query keys include the authenticated user and exact workspace/project/
environment scope. Privileged invalidations and successful local secret
mutations invalidate relevant secret metadata and version queries. The
application gates access on the authorized private subscription and removes
secret query data when that access is lost. No plaintext or envelopes are
stored as query data. Ordinary project/environment lifecycle changes also
affect whether scoped secret mutations are permitted.

Observed queries reload authoritative state through RPC.

Local project, environment and target mutation handling also invalidates
the affected queries.
This prevents the requesting client from depending exclusively on
realtime publication delivery.

Inactive queries remain subject to normal query cache invalidation
and refetch behavior.

The web application does not modify authoritative project, environment
or target state directly from realtime notification payloads.

Archived projects and their environments become read-only once the
updated project state is retrieved. Archived environments are also
read-only until restored.

The editing and lifecycle confirmation interfaces detect observed
changes to project, environment or target metadata, target assignments
or lifecycle state while a dialog is open and prevent submission of an outdated form or
confirmation.

Full optimistic concurrency control using a client-provided resource
version is not currently implemented.

Local mutation handling and realtime notifications can both trigger
query invalidation. This may result in additional RPC requests.

## Reconnection and recovery

Clients invalidate project, environment and target queries after subscribing,
including after reconnecting to a different backend instance. Authorized
secret metadata is similarly refreshed after subscription or reconnection
to the privileged secret channel.

Realtime notifications invalidate the corresponding cached queries.

A durable event history, guaranteed event delivery and transactional
outbox are not currently implemented.

Missed notifications are recovered through state synchronization rather
than replaying individual events.

## Structured Logging

RPC requests receive server-generated request IDs.

Structured logs associated with project, environment, target and secret
mutations and subsequent publications use the same request ID. Secret
operational logs avoid names, values, envelopes, provider tokens and
raw request or response bodies.

This enables correlation between:

- RPC execution
- Project, environment, target and secret mutations, including target assignments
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
- Cross-node publication of all target lifecycle and environment binding events.
- Cross-node reads of updated target lists, metadata and environment assignments.
- Workspace isolation and rejection of unauthorized target and binding operations.
- Absence of publications for rejected or unchanged target and assignment operations.
- Target and binding publication after committed audit records; rollback or post-commit broker failure behavior.
- Privileged secret events across nodes, scoped metadata reload and maximum-size secret value write over WebSocket.
- Rejection of member, viewer and foreign-workspace secret subscriptions and client publications.
- No publication for lifecycle no-ops or rolled-back mutations, and preservation of committed state on broker failure.
- Role downgrade, private subscription revalidation, continued ordinary workspace access and cross-node session invalidation.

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
