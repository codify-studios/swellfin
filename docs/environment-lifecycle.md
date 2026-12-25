# Environment Lifecycle

## Overview

An environment is a named, project-scoped resource representing a
logical deployment context, such as development, staging or production.

Every environment belongs to exactly one project. Its workspace is
derived from that project. Environment names and slugs are chosen by
the user; new projects do not automatically receive environments.

The current implementation manages metadata, lifecycle state and optional
assignment to a workspace deployment target. Scoped encrypted secret
management is separately available to owners and administrators. An
environment does not provision infrastructure, isolate running workloads,
connect to runtime hosts or perform builds and deployments.

## Data Model

Each environment contains:

- A UUID identifier.
- An immutable parent project identifier.
- An optional deployment target identifier.
- A name, slug and description.
- Creation and modification timestamps.
- An optional archival timestamp.

The database enforces a required foreign key from environments to
projects with `ON DELETE RESTRICT` and a unique index on the parent
project identifier and slug.

The workspace identifier is derived from the parent project rather
than stored redundantly on the environment. The nullable
`deployment_target_id` foreign key references a workspace-owned target
with `ON DELETE RESTRICT` and has its own index. The backend enforces
that the target belongs to the same workspace as the parent project.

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

Archiving an environment reserves its slug and retains its metadata and
attached secrets. Secret application mutations become read-only until the
environment and its parent project are restored.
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
| Assign, replace or remove target | Yes | Yes | No | No |
| Archive | Yes | Yes | No | No |
| Restore | Yes | Yes | No | No |
| Permanently delete archived environment | Yes | No | No | No |

The backend validates that the project belongs to the requested
workspace and that the environment belongs to the requested project.
Membership in another workspace or access to a sibling project does
not authorize a mismatched request.

All mutations are denied when the parent project is archived.
Read access remains available to authorized workspace members. Secret
metadata is separately restricted to owners and administrators.

## Deployment Target Assignment

New environments are unassigned. Owners and administrators may
assign or replace an active Docker Engine or Podman target from
the same workspace, or remove the assignment. Multiple environments
may reference the same target. Members and viewers can read the
assignment but cannot change it.

The environment and its parent project must be active. Archived
projects and environments retain existing assignments; restore them
before changing or removing an assignment. A target cannot be archived
while any environment references it, including archived environments.
Deleting an eligible archived environment removes only that
environment's reference; it does not archive or delete the target.

Metadata updates do not change target assignments. Assignments are
managed through separate RPC methods and identify configuration only;
they do not connect to a host or trigger deployment operations.

See [Deployment Targets](deployment-targets.md).

## Scoped Secret Dependencies

An environment may own encrypted, versioned secrets. The backend validates
the workspace and complete parent hierarchy; secret access is limited to
owners and administrators. Their application mutations require an active
project and environment. An archived environment retains its secrets and
can expose their metadata to privileged users, but they are read-only.

An environment cannot be permanently deleted while any directly scoped
secret exists, including disabled secrets. Restore the environment and
parent project as needed, then disable and explicitly delete every
environment secret as workspace owner. Only then archive and delete the
environment. Environment deletion never removes project- or workspace-scoped
secrets. The database enforces the environment-secret dependency with
`ON DELETE RESTRICT`.

See [Secret Management](secret-management.md).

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
2. Restore any archived environments containing secrets and explicitly
   disable and delete their scoped secrets as owner.
3. Archive each remaining active environment.
4. Permanently delete every archived environment.
5. Disable and permanently delete any direct project-scoped secrets.
6. Archive the project.
7. Permanently delete the project.

Only a workspace owner may perform either permanent deletion.
No dependent environment or secret is silently deleted by project deletion.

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
| `environment.bindTarget` | Workspace, project, environment and target | Updated environment |
| `environment.unbindTarget` | Workspace, project and environment | Updated environment |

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
the nullable `archivedAt` and `deploymentTargetId` fields.

### Assign or replace a target

`environment.bindTarget` accepts:

```json
{
  "workspaceId": "<workspace-id>",
  "projectId": "<project-id>",
  "environmentId": "<environment-id>",
  "targetId": "<target-id>"
}
```

The target must be active and scoped to the same workspace. An unknown
or foreign target uses the same generic not-found response. An archived
target returns conflict.

`environment.unbindTarget` accepts only the workspace, project and
environment identifiers. It clears the assignment. Both methods return
environment metadata with the resulting `deploymentTargetId` (UUID
string or null). Repeating an unchanged assignment or unassignment
is a no-op.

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

Deletion requires an archived environment, an active parent project and
no directly associated secrets (including disabled secrets). A successful response contains only the deleted resource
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
| `404` | Project, environment or target not found in the requested scope. |
| `409` | Slug, lifecycle or database constraint conflict. |

Missing and out-of-scope resources are not disclosed through
cross-project or cross-workspace lookups.

## Transactions and Concurrency

Environment mutations run inside PostgreSQL transactions. They lock
the parent project before modifying an environment and lock existing
environment rows when changing them. This coordinates environment
changes with the project lifecycle.

Database constraints preserve slug uniqueness and prevent deletion
of a project or target referenced by an environment and deletion of an
environment referenced by a secret. Secret mutations and environment
deletion coordinate through parent row locks and restrictive foreign keys. Binding mutations
lock the parent project, then the environment, then the active target
when assigning it. Target archival takes the same target lock before
checking environment references, preventing a concurrent assignment
from racing with archival.

Updating unchanged normalized metadata, archiving an already
archived environment, restoring an already active environment,
and repeating unchanged environment target bindings or removals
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
| `environment.target.bound` | Environment target assigned or replaced. |
| `environment.target.unbound` | Environment target assignment removed. |

Audit events use resource type `environment`. They contain actor,
workspace and environment identifiers and, for RPC requests,
the server-generated request ID. They do not contain previous
or updated metadata values, previous/new target identifiers or the deletion confirmation slug.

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
slug confirmation dialog for permanent deletion. Environment cards also
display the assigned target and provider. Owners and administrators can
open a separate assignment dialog on active environments, select an
active workspace target, or remove the assignment. Changes require
explicit confirmation. Owners and administrators can also manage scoped
secrets within environment cards. Archived environments retain metadata-only
secret access; the backend rejects secret mutations until restored.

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
and broker failures. Target-related tests additionally cover binding
permissions, reference constraints, binding rollback, idempotence,
concurrent archival versus binding and distributed assignment events. Secret
dependency integration tests verify rejection of environment deletion while
active or disabled secrets remain and preservation of scope boundaries.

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
runtime secret consumption and runtime workload management are planned as
separate features. Encrypted secret storage and deletion restrictions are
implemented. See [Architecture](architecture.md) and the [Roadmap](../ROADMAP.md).

Future resources attached to environments must introduce explicit
dependency rules. Archiving or deleting an environment must not
silently destroy running workloads, deployment resources or secrets.
