# Project Lifecycle

## Overview

swellfin supports reversible project archival instead of immediate
destructive deletion.

Projects belong to a workspace and have a unique identifier and a
workspace-scoped slug.

Archival allows authorized workspace administrators to remove projects
from active use while preserving their metadata and audit history.

## Lifecycle States

A project has one of two lifecycle states:

| State | Description |
| --- | --- |
| Active | The project is available in the active project list and can be edited by authorized members. |
| Archived | The project is excluded from the active project list and is read-only. |

New projects are active by default.

The lifecycle state is represented by the nullable `archived_at`
database field.

- `NULL` represents an active project.
- A timestamp represents an archived project.

There is no separate lifecycle status column.

## State Transitions

```mermaid
stateDiagram-v2
    [*] --> Active: Create
    Active --> Archived: Archive
    Archived --> Active: Restore
```

Only archival and restoration are currently supported.

Permanent project deletion is not implemented.

## Permissions

All project operations require an authenticated session and an existing
membership in the associated workspace.

| Operation | Owner | Admin | Member | Viewer |
| --- | --- | --- | --- | --- |
| List active projects | Yes | Yes | Yes | Yes |
| List archived projects | Yes | Yes | Yes | Yes |
| Retrieve project details | Yes | Yes | Yes | Yes |
| Create projects | Yes | Yes | Yes | No |
| Update active projects | Yes | Yes | Yes | No |
| Archive projects | Yes | Yes | No | No |
| Restore projects | Yes | Yes | No | No |

Archived projects cannot be edited by any workspace role.

Authorization is enforced by the backend independently of frontend
navigation, button visibility or cached workspace information.

Project queries and mutations must remain scoped to the requested
workspace.

## Archival

Archiving a project:

- Sets its archival timestamp.
- Updates its modification timestamp.
- Preserves its identifier, workspace, name, slug and description.
- Removes it from the active project list.
- Makes its metadata read-only.
- Records a `project.archived` audit event.
- Publishes a `project.archived` workspace notification after commit.

Archival does not remove the project from PostgreSQL.

Archiving an already archived project is an idempotent no-op.

## Restoration

Restoring a project:

- Clears its archival timestamp.
- Updates its modification timestamp.
- Returns it to the active project list.
- Allows authorized workspace members to edit its metadata again.
- Records a `project.restored` audit event.
- Publishes a `project.restored` workspace notification after commit.

Restoration preserves the original project identifier and metadata.

Restoring an already active project is an idempotent no-op.

## Slug Reservation

Project slugs remain unique within their workspace.

Archived projects retain their reserved slugs.

Creating or updating another project with a slug reserved by an
archived project is rejected as a conflict.

This ensures that an archived project can be restored without
renaming its slug or resolving a naming conflict.

The same slug may be used in different workspaces.

## Application RPC

Project lifecycle operations are exposed through authenticated
Centrifuge RPC methods.

| Method | Description |
| --- | --- |
| `project.list` | Retrieve active or archived projects. |
| `project.get` | Retrieve metadata for an active or archived project. |
| `project.create` | Create an active project. |
| `project.update` | Update active project metadata. |
| `project.archive` | Archive a project. |
| `project.restore` | Restore a project. |

### Listing Projects

By default, `project.list` returns active projects.

Active project request:

```json
{
  "workspaceId": "<workspace-id>",
  "archived": false
}
```

Archived project request:

```json
{
  "workspaceId": "<workspace-id>",
  "archived": true
}
```

The `archived` field is optional. When omitted, the request returns
active projects.

If provided, it must be a boolean value.

### Archive and Restore Requests

Both `project.archive` and `project.restore` use the following
request structure:

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>"
}
```

The actor identity is obtained from the authenticated session and
must not be supplied by the client.

Both methods return the resulting project metadata.

Project responses include the nullable `archivedAt` field.

Active project:

```json
{
  "archivedAt": null
}
```

Archived project:

```json
{
  "archivedAt": "2026-01-01T12:00:00Z"
}
```

These examples show only the lifecycle field. Actual project
responses contain the remaining project metadata.

## Consistency

Lifecycle mutations and their required audit events are persisted
within the same PostgreSQL transaction.

If audit persistence fails, the lifecycle mutation is rolled back.

Concurrent lifecycle requests must not produce duplicate successful
audit events for an unchanged state.

No-op lifecycle requests do not:

- Modify project metadata.
- Modify project timestamps.
- Create additional audit events.
- Publish additional realtime notifications.

Archived projects are protected against metadata updates by backend
state validation and conditional database mutations.

Full client-provided resource version-based optimistic concurrency
control is not currently implemented.

## Audit Logging

The following audit events are associated with project lifecycle
operations:

| Action | Description |
| --- | --- |
| `project.created` | Project created successfully. |
| `project.updated` | Active project metadata changed successfully. |
| `project.archived` | Project archived successfully. |
| `project.restored` | Project restored successfully. |

Audit events contain internal actor, workspace and project identifiers.

HTTP and RPC requests receive server-generated request IDs.

The corresponding mutation, audit event and realtime publication
attempt can be correlated through the request ID.

Rejected mutations and unchanged lifecycle requests do not generate
successful lifecycle audit events.

See [Audit Logging](audit-logging.md) for additional information.

## Realtime Synchronization

Lifecycle notifications are published to the existing workspace
channel:

```text
workspace:<workspace-id>
```

Supported lifecycle notifications:

```json
{
  "type": "project.archived"
}
```

```json
{
  "type": "project.restored"
}
```

Notifications contain the event type rather than complete project
metadata.

The web application invalidates project queries associated with the
affected workspace and reloads authoritative application state.

This includes:

- Active project lists.
- Archived project lists.
- Project detail queries.

Publication takes place only after a successful database commit.

Publication failure does not roll back an already committed lifecycle
mutation.

No additional project-specific WebSocket subscription is required.

See [Realtime Architecture](realtime.md) for additional information.

## Web Interface

The Projects page provides separate Active and Archived views.

The selected view is represented in the URL so that it survives
page reloads and can be bookmarked.

Archived projects remain accessible through their project detail
pages.

Project detail pages display the current lifecycle state and the
archival timestamp when applicable.

Owners and administrators can archive or restore projects through
confirmation dialogs.

Archived project detail pages do not provide metadata editing
controls.

The lifecycle confirmation dialog detects observed changes to the
project while open and prevents submission of an outdated
confirmation.

Backend authorization and lifecycle validation remain authoritative.

Successful local mutations invalidate relevant project queries
without depending exclusively on realtime event delivery.

## Testing

All automated lifecycle tests are implemented in Go.

Integration coverage includes:

- Role-based archival and restoration permissions.
- Workspace and project ownership boundaries.
- Active and archived project list filtering.
- Retrieval of archived project metadata.
- Rejection of archived project updates.
- Workspace-scoped slug reservation.
- Idempotent archival and restoration.
- Concurrent archival requests.
- Transaction rollback on audit persistence failure.
- Request ID correlation.
- Publication after successful commit.
- Cross-node lifecycle event delivery.
- Absence of publications for rejected or unchanged mutations.
- Preservation of committed state when publication fails.

Tests require dedicated PostgreSQL and Valkey test infrastructure.

Configure the isolated integration-test environment described in
[Local Development](development.md).

Run the lifecycle RPC integration tests from the repository root:

```bash
go test -count=1 -v ./internal/transport/rpc \
  -run '^(TestProjectLifecycleRPC|TestDistributedProjectLifecycleEvents)$'
```

## Future Considerations

Permanent project deletion is intentionally separate from archival.

Future deletion operations must define authorization, dependency
handling, confirmation requirements and audit behavior before
destructive changes are introduced.

Application builds, deployments, environments and runtime workload
management are not currently implemented.

Archival therefore does not currently stop workloads, remove
containers or delete deployment resources.

Future runtime features must explicitly define how project archival
interacts with dependent resources and running workloads.
