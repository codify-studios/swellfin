# Project Lifecycle

## Overview

swellfin supports a controlled project lifecycle with reversible
archival, restoration and explicitly confirmed permanent deletion.

Projects belong to a workspace and have a unique identifier and a
workspace-scoped slug.

Archival allows authorized workspace administrators to remove projects
from active use while preserving their metadata and audit history.

Permanent deletion is restricted to workspace owners and requires
the project to be archived first and contain no environments or directly associated secrets.

## Lifecycle States

A persisted project has one of two lifecycle states:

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

Deleted projects are removed from the database. Deletion is not a
persisted lifecycle state.

## State Transitions

```mermaid
stateDiagram-v2
    [*] --> Active: Create
    Active --> Archived: Archive
    Archived --> Active: Restore
    Archived --> [*]: Delete
```

Active projects cannot be deleted directly.

Archived projects may be restored or, if they contain no environments or
directly associated secrets, permanently deleted.

Deleted projects cannot be restored through application operations.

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
| Permanently delete archived projects | Yes | No | No | No |

Archived projects cannot be edited by any workspace role. All
environment mutations also require an active parent project. Scoped secret
metadata remains available to owners/admins, but application secret mutations
require active parents.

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
- Makes its metadata, contained environments and project/environment secret management read-only.
- Records a `project.archived` audit event.
- Publishes a `project.archived` workspace notification after commit.

Archival does not remove the project from PostgreSQL and does not
change the archival timestamps of its environments.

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
Each environment retains its own archival state.

Restoring an already active project is an idempotent no-op.

## Permanent Deletion

Permanent deletion is a destructive and irreversible application
operation.

The following requirements must be satisfied:

1. The request belongs to an authenticated user.
2. The user has the owner role in the requested workspace.
3. The project belongs to that workspace.
4. The project is currently archived.
5. The supplied confirmation slug exactly matches the project slug.
6. The project contains no active or archived environments.
7. The project contains no project-scoped secrets, including disabled secrets.

The confirmation slug is case-sensitive and must not be normalized,
trimmed or otherwise modified.

The database enforces environment-to-project and secret-to-project
foreign keys using `ON DELETE RESTRICT`. Backend dependency validation,
parent row locks and database constraints prevent cascading deletion
and protect against concurrent dependent resource creation.

To remove a project with dependent resources, restore the project first.
Restore any archived environments with secrets, disable and explicitly
delete those environment secrets, then archive and delete each environment.
Disable and explicitly delete all direct project secrets while the project
is active. Finally archive and permanently delete the project. Only a
workspace owner may permanently delete these resources. Existing audit
records are retained. Workspace-scoped secrets are not deleted.

See [Environment Lifecycle](environment-lifecycle.md) and
[Secret Management](secret-management.md) for details.

Successful deletion:

- Removes the project record and its metadata from PostgreSQL.
- Removes the project from subsequent project list responses.
- Makes the original project identifier unavailable.
- Releases the reserved project slug.
- Preserves existing audit events.
- Records a `project.deleted` audit event.
- Publishes a `project.deleted` workspace notification after commit.

Administrators, members and viewers cannot permanently delete projects.

A repeated deletion request for an already deleted project returns
a not-found error.

A request that conflicts with a concurrent project mutation may
return a conflict error.

Deleted projects cannot be restored.

Creating a new project with the same slug creates a different
project with a new identifier.

Permanent deletion does not delete associated audit records.

## Slug Reservation

Project slugs remain unique within their workspace.

Archived projects retain their reserved slugs.

Creating or updating another project with a slug reserved by an
archived project is rejected as a conflict.

This ensures that an archived project can be restored without
renaming its slug or resolving a naming conflict.

A slug becomes available again after the corresponding project
has been permanently deleted and the deletion transaction has
successfully committed.

If deletion is rolled back, the slug reservation is preserved.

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
| `project.delete` | Permanently delete an archived project. |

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

### Delete Request

The `project.delete` method uses the following request structure:

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "confirmationSlug": "my-project"
}
```

All three fields are required.

The confirmation slug must exactly match the current project slug.

The actor identity and authorization are determined by the backend.

A successful deletion returns:

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<deleted-project-id>"
}
```

The response contains the deleted resource identifiers rather than
the previous project metadata.

### Error Responses

| Code | Description |
| --- | --- |
| `101` | Invalid or expired session. |
| `103` | Insufficient permissions. |
| `107` | Invalid request or incorrect deletion confirmation. |
| `404` | Project not found within the requested workspace. |
| `409` | Project lifecycle conflict or database constraint violation. |
| `100` | Internal operation failure. |

An active project or a project with remaining environments or directly
associated secrets cannot be permanently deleted and returns a conflict error.

A failed request returns no successful project mutation result.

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

Permanent deletion uses a conditional database mutation scoped to
the project identifier, workspace identifier, project slug,
modification timestamp and archival timestamp observed during
the operation.

This protects the deletion against concurrent changes between
project validation and the database mutation. Project deletion locks
the project row; dependent environment and secret mutations also
coordinate through parent locks. Restrictive foreign keys prevent
deletion of a referenced project.

Concurrent deletion requests cannot both successfully remove the
same project.

Concurrent deletion and restoration cannot both successfully
change the same archived project.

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
| `project.deleted` | Archived project permanently deleted successfully. |

Audit events contain internal actor, workspace and project identifiers.

HTTP and RPC requests receive server-generated request IDs.

The corresponding mutation, audit event and realtime publication
attempt can be correlated through the request ID.

Rejected mutations and unchanged lifecycle requests do not generate
successful lifecycle audit events.

Previously recorded project audit events remain available after
the project record has been permanently deleted, subject to future
audit retention policies.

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

```json
{
  "type": "project.deleted"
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

Project archival, restoration and deletion notifications also
invalidate environment queries within the workspace.

A deleted project is absent from subsequent project lists.

A subsequent detail request for the deleted project returns a
not-found error to authorized workspace members.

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
controls. Their environments remain visible but are read-only. Scoped
secret management is visible only to owners/admins and becomes read-only
when its parent is archived.

Only workspace owners may access the permanent deletion dialog
for an archived project.

The deletion dialog requires explicit entry of the exact project
slug and explains the irreversible nature of the operation and
the requirement to delete dependent environments and project secrets first.

The editing and lifecycle confirmation dialogs detect observed
changes to project metadata or lifecycle state and prevent
submission of outdated confirmations.

Backend authorization and lifecycle validation remain authoritative.

Successful local mutations invalidate relevant project queries
without depending exclusively on realtime event delivery.

The deletion mutation is managed at the project detail page level.

Following a successful deletion response, the requesting client
returns to the archived project list.

Other subscribed clients invalidate their project queries and
retrieve the updated authoritative state.

If another client is displaying a deleted project, its subsequent
detail request returns a not-found response.

## Testing

All automated lifecycle tests are implemented in Go.

Integration coverage includes:

- Role-based archival and restoration permissions.
- Owner-only permanent deletion.
- Rejection of active project deletion.
- Rejection of project deletion with active or archived environments.
- Rejection of project deletion with directly associated secrets, including disabled secrets.
- Exact slug confirmation.
- Workspace and project ownership boundaries.
- Active and archived project list filtering.
- Retrieval of archived project metadata.
- Rejection of archived project updates.
- Workspace-scoped slug reservation.
- Slug release after successful deletion.
- Preservation of existing audit history after deletion.
- Idempotent archival and restoration.
- Rejection of repeated deletion and restoration of deleted projects.
- Concurrent archival requests.
- Concurrent deletion requests.
- Concurrent deletion and restoration.
- Transaction rollback on audit persistence failure.
- Preservation of project metadata and slug reservation on rollback.
- Request ID correlation.
- Publication after successful commit.
- Cross-node lifecycle event delivery.
- Absence of publications for rejected or unchanged mutations.
- Preservation of committed state when publication fails.

Tests require dedicated PostgreSQL and Valkey test infrastructure.

Configure the isolated integration-test environment described in
[Local Development](development.md).

Run the project lifecycle service tests from the repository root:

```bash
go test -count=1 -v ./internal/modules/projects \
  -run '^(TestProjectLifecycle|TestProjectDelete)$'
```

Run the lifecycle RPC integration tests:

```bash
go test -count=1 -v ./internal/transport/rpc \
  -run '^(TestProjectLifecycleRPC|TestDistributedProjectLifecycleEvents|TestProjectDeleteRPC|TestDistributedProjectDeletionEvents)$'
```

## Future Considerations

Environment management is implemented, but application builds,
deployments and runtime workload management are not yet implemented.

Project archival blocks changes to existing environments but does
not currently stop workloads, remove containers or delete deployment
resources.

Permanent project deletion requires that all environments and directly
associated secrets have been removed explicitly. Secret storage is
implemented, with immutable scope and separate deletion safeguards.
The current data model does not yet contain deployment or runtime resources.

Future project-dependent resources must introduce explicit
dependency rules before they are connected to the project
deletion lifecycle.

Destructive operations must not silently cascade into dependent
deployment resources or running workloads.

Future resource schemas must enforce appropriate deletion
constraints, supported by backend validation and integration tests.

The platform must explicitly define how archival, restoration
and permanent deletion interact with future deployments, secret usage,
build artifacts and running workloads.
