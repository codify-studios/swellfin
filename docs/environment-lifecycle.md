# Environment Lifecycle

## Overview

An environment is a named, project-scoped resource representing a
logical deployment context, such as development, staging or production.

Every environment belongs to exactly one project. Its workspace is
derived from that project. Environment names and slugs are chosen by
the user; new projects do not automatically receive environments.

The current implementation manages metadata and lifecycle state.
It does not provision infrastructure, isolate running workloads,
configure deployment targets, store secrets or perform builds and
deployments.

## Data Model

Each environment contains:

- A UUID identifier.
- An immutable parent project identifier.
- A name, slug and description.
- Creation and modification timestamps.
- An optional archival timestamp.

The database enforces a required foreign key from environments to
projects with `ON DELETE RESTRICT` and a unique index on the parent
project identifier and slug.

The workspace identifier is derived from the parent project rather
than stored redundantly on the environment.

### Metadata Validation

| Field | Rules |
| --- | --- |
| Name | Required after trimming; maximum 120 UTF-8 bytes. |
| Slug | Trimmed and normalized to lowercase; maximum 63 bytes; lowercase ASCII letters, digits and single hyphens between segments. |
| Description | Trimmed; maximum 1000 UTF-8 bytes. |

Invalid UTF-8 and null bytes in text fields are rejected.

Slugs must be unique within a project, including archived
environments. Different projects may use the same slug.

An environment cannot be moved to another project through the
metadata update operation.

## Lifecycle

| State | Description |
| --- | --- |
| Active | Included in active lists; metadata can be edited by authorized members when the parent project is active. |
| Archived | Included in archived lists; metadata and slug are retained and cannot be edited until restoration. |

New environments are active. The nullable `archived_at` database
field represents the archival state. Permanent deletion removes
the database record rather than setting a third state.

```mermaid
stateDiagram-v2
    [*] --> Active: Create
    Active --> Archived: Archive
    Archived --> Active: Restore
    Archived --> [*]: Delete
```

All transitions require an active parent project.

Archiving an environment reserves its slug and retains its metadata.
Restoring it clears its archival timestamp and returns it to the
active list. Permanent deletion releases the slug after commit.

Creating a new environment with the same slug after deletion assigns
a new identifier. Existing audit events retain the original identifier.

## Permissions

An authenticated session and membership in the project's workspace
are required for all operations.

| Operation | Owner | Admin | Member | Viewer |
| --- | --- | --- | --- | --- |
| List active or archived environments | Yes | Yes | Yes | Yes |
| Retrieve environment details | Yes | Yes | Yes | Yes |
| Create | Yes | Yes | Yes | No |
| Edit active environment | Yes | Yes | Yes | No |
| Archive | Yes | Yes | No | No |
| Restore | Yes | Yes | No | No |
| Permanently delete archived environment | Yes | No | No | No |

The backend validates that the project belongs to the requested
workspace and that the environment belongs to the requested project.
Membership in another workspace or access to a sibling project does
not authorize a mismatched request.

All mutations are denied when the parent project is archived.
Read access remains available to authorized workspace members.

## Interaction with Project Lifecycle

Archiving a project does not archive its environments individually,
change their archival timestamps or delete them. All contained
environments become read-only while the parent is archived.

Restoring the project makes environment management available again
according to each environment's own archival state and the caller's
workspace role.

A project cannot be permanently deleted while any active or archived
environment belongs to it. This rule is enforced by backend validation
and the database foreign key.

To permanently delete a project that contains environments:

1. Restore the project if it is archived.
2. Archive each remaining active environment.
3. Permanently delete every archived environment.
4. Archive the project.
5. Permanently delete the project.

Only a workspace owner may perform either permanent deletion.
No dependent environment is silently deleted by project deletion.

See [Project Lifecycle](project-lifecycle.md).

## Application RPC

| Method | Required scope | Result |
| --- | --- | --- |
| `environment.list` | Workspace and project | Environment list |
| `environment.get` | Workspace, project and environment | Environment metadata |
| `environment.create` | Workspace and project | Created environment |
| `environment.update` | Workspace, project and environment | Updated environment |
| `environment.archive` | Workspace, project and environment | Environment metadata |
| `environment.restore` | Workspace, project and environment | Environment metadata |
| `environment.delete` | Workspace, project and environment | Deleted resource identifiers |

All RPC methods use the authenticated session to determine the actor.
Clients must not supply a user identifier or role as authorization.

### List

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "archived": false
}
```

The optional boolean `archived` filter defaults to false. When true,
only archived environments are returned. The response is an object
with an `environments` array. Empty results use an empty array.

### Create

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "name": "Production",
  "slug": "production",
  "description": "Production deployment context"
}
```

### Update

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "environmentId": "<environment-id>",
  "name": "Production",
  "slug": "production",
  "description": "Updated description"
}
```

Metadata updates supply the name, slug and description together.

### Retrieve, Archive and Restore

Each of these methods uses the same identifier structure:

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "environmentId": "<environment-id>"
}
```

A metadata response includes `id`, `workspaceId`, `projectId`,
`name`, `slug`, `description`, `createdAt`, `updatedAt` and
the nullable `archivedAt` field.

### Permanent Deletion

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "environmentId": "<environment-id>",
  "confirmationSlug": "production"
}
```

The confirmation must match the current environment slug exactly.
No trimming or normalization is performed on the confirmation value.

Deletion requires an archived environment and an active parent
project. A successful response contains only the deleted resource
identifiers:

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "environmentId": "<deleted-environment-id>"
}
```

Repeated deletion of a deleted environment returns not found.

### Error Responses

| Code | Description |
| --- | --- |
| `100` | Internal operation failure. |
| `101` | Invalid or expired session. |
| `103` | Insufficient permissions. |
| `107` | Invalid request, metadata or slug confirmation. |
| `404` | Project or environment not found in the requested scope. |
| `409` | Slug, lifecycle or database constraint conflict. |

Missing and out-of-scope resources are not disclosed through
cross-project or cross-workspace lookups.

## Transactions and Concurrency

Environment mutations run inside PostgreSQL transactions. They lock
the parent project before modifying an environment and lock existing
environment rows when changing them. This coordinates environment
changes with the project lifecycle.

Database constraints preserve slug uniqueness and prevent deletion
of a project referenced by an environment.

Updating unchanged normalized metadata, archiving an already
archived environment, and restoring an already active environment
are no-op operations. No-op operations do not change timestamps,
create additional audit events or publish realtime notifications.

All mutation authorization and lifecycle checks remain applicable
to no-op requests.

Audit persistence is required within the same transaction. An audit
failure rolls back the environment mutation. Full client-provided
resource version-based optimistic concurrency control is not
implemented.

## Audit and Realtime

Successful state changes record audit actions and publish workspace
notifications with matching event names:

| Action | Description |
| --- | --- |
| `environment.created` | Environment created. |
| `environment.updated` | Environment metadata changed. |
| `environment.archived` | Environment archived. |
| `environment.restored` | Environment restored. |
| `environment.deleted` | Environment permanently deleted. |

Audit events use resource type `environment`. They contain actor,
workspace and environment identifiers and, for RPC requests,
the server-generated request ID. They do not contain previous
or updated metadata values or the deletion confirmation slug.

Existing audit history is retained after environment deletion.

Notifications are published only after the mutation and audit record
have committed. Publication errors are logged without rolling back
committed state.

```json
{
  "type": "environment.created"
}
```

Events use the existing `workspace:<workspace-id>` channel and
contain the event type rather than environment data. They trigger
query invalidation, not direct client-side state mutation.

See [Audit Logging](audit-logging.md) and
[Realtime Architecture](realtime.md).

## Web Interface

Environment management is part of the project details page:

Projects → Project details → Environments.

The interface provides separate active and archived lists, create
and edit forms, archival and restoration confirmation, and an exact
slug confirmation dialog for permanent deletion.

The interface hides or disables actions according to workspace roles,
project state, environment state and connection availability.
The backend remains authoritative.

The forms detect observed metadata or lifecycle changes while a
dialog is open. Local mutation handling and workspace notifications
invalidate relevant queries. Subscribing and reconnecting trigger
state synchronization.

There is no separate environment details route at this stage.

## Testing

Go integration tests cover metadata validation, project and workspace
isolation, all lifecycle permissions, slug reservation, exact slug
confirmation, archived parent restrictions, project deletion
dependencies, transaction rollback, audit correlation, concurrent
creation and lifecycle operations, distributed realtime publication
and broker failures.

Use the isolated PostgreSQL and Valkey test environment described
in [Local Development](development.md).

Environment service tests:

```bash
go test -count=1 -v ./internal/modules/environments
```

Environment RPC and distributed realtime tests:

```bash
go test -count=1 -v ./internal/transport/rpc \
  -run '^(TestEnvironmentRPC|TestDistributedEnvironmentEvents)$'
```

The full integration suite should also be run to cover the existing
project, authentication and distributed authorization behavior.

Frontend checks use formatting, linting, TypeScript compilation
and the production build. Environment management can additionally
be exercised through the project detail page using two browser tabs.

## Future Considerations

Deployment connectivity, target capability checks, build execution,
secret management and runtime workload management require separate
architectural decisions.

Future resources attached to environments must introduce explicit
dependency rules. Archiving or deleting an environment must not
silently destroy running workloads, deployment resources or secrets.
