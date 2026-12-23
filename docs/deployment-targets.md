# Deployment Targets

## Scope

A deployment target represents a workspace-owned destination for future
application deployments. Targets can be registered independently of
projects and explicitly assigned to project environments.

The current implementation manages target metadata and bindings. It
does not connect to runtime hosts, deploy workloads, store host
credentials or probe host health.

## Provider Catalog

| Provider ID | Runtime provider |
| --- | --- |
| `docker` | Docker Engine |
| `podman` | Podman |

A provider entry identifies a supported registration type, not a
verified runtime connection. Compose is a deployment mode, not a
separate target provider. Its execution will be implemented later.

The provider kind is immutable after creation. Changing the runtime
provider requires registering another target and explicitly updating
the affected environment bindings.

## Data Model

Each target has:

- A stable UUID and immutable workspace ownership.
- A name (1–120 bytes), a slug (1–63 bytes) and an optional description
  (up to 1000 bytes).
- An immutable provider kind.
- Creation and modification timestamps.
- A nullable archival timestamp.

Names and descriptions are trimmed. Slugs are trimmed, normalized to
lowercase, and consist of ASCII letters and digits separated by single
hyphens. Slugs must be unique within their workspace, including archived
targets. The same slug may be used in different workspaces.

An environment has an optional `deploymentTargetId` referencing a
target. Multiple environments in the same workspace may reference the
same target. No assignment is created automatically.

PostgreSQL foreign keys restrict deletion of referenced targets and
workspaces. The service layer additionally enforces workspace ownership
and lifecycle rules: the target reference alone does not establish
workspace authorization.

## Permissions

| Operation | Owner | Admin | Member | Viewer |
| --- | --- | --- | --- | --- |
| Read provider catalog, list or inspect targets | Yes | Yes | Yes | Yes |
| Create or edit active targets | Yes | Yes | No | No |
| Archive or restore targets | Yes | Yes | No | No |
| Assign, replace or remove environment targets | Yes | Yes | No | No |

Every operation requires an authorized workspace membership. Assignment
operations also validate the environment and its parent project within
that same workspace. The backend remains authoritative regardless of
which controls the frontend displays.

## Lifecycle and Reference Rules

Active targets can be edited and assigned to active environments when
their parent project is also active.

A target can be archived only when no environment references it.
Archived environments and environments in archived projects retain
their bindings and therefore also block target archival. Restore the
parent project and environment when necessary before removing or
changing their bindings. Archival never implicitly removes assignments.

Archived targets remain readable through the archived list and detail
RPC, reserve their slugs, and cannot be edited or newly assigned.
Restoration returns the target to the active list.

Deleting an environment does not delete its target. There is no
permanent target deletion RPC at this stage.

Repeated archive or restore requests, unchanged normalized metadata,
and unchanged assignment/removal requests are no-ops after their
applicable authorization and lifecycle checks. They do not update
timestamps, create audit events or publish realtime notifications.

## RPC Contract

All methods use the authenticated WebSocket RPC connection. The actor
is determined from the validated session, never supplied by the client.

| Method | Request fields | Response |
| --- | --- | --- |
| `target.providers` | `workspaceId` | `{ providers: [...] }` |
| `target.list` | `workspaceId`, optional `archived` (boolean, default false) | `{ targets: [...] }` |
| `target.get` | `workspaceId`, `targetId` | Target summary |
| `target.create` | `workspaceId`, `name`, `slug`, `provider`, optional `description` | Target summary |
| `target.update` | `workspaceId`, `targetId`, `name`, `slug`, `description` | Target summary |
| `target.archive` | `workspaceId`, `targetId` | Target summary |
| `target.restore` | `workspaceId`, `targetId` | Target summary |
| `environment.bindTarget` | `workspaceId`, `projectId`, `environmentId`, `targetId` | Environment summary |
| `environment.unbindTarget` | `workspaceId`, `projectId`, `environmentId` | Environment summary |

Provider catalog entries contain `id`, `name` and `description`.
Target summaries contain `id`, `workspaceId`, `name`, `slug`,
`description`, `provider`, `createdAt`, `updatedAt` and `archivedAt`.
Environment summaries include the resulting `deploymentTargetId`
(UUID string or null).

Malformed requests, unsupported fields and invalid identifiers are
rejected. Host endpoints and credential fields are not accepted by
target registration.

Missing or invalid sessions produce unauthorized errors. Insufficient
workspace roles produce permission-denied errors. Missing and foreign
resources in an authorized workspace use the same not-found response.
Duplicate slugs, unsafe lifecycle operations and referenced target
archival produce conflict errors.

## Consistency

Target changes and environment assignments are committed together with
their required audit events in PostgreSQL. Audit persistence failure
rolls back the operation.

Environment binding changes acquire the parent project and environment
row locks before validating and locking the destination target. Target
archival locks the target row before checking environment references.
It does not acquire environment row locks. This shared target lock
serializes new assignments against archival without reversing the
project/environment/target lock order.

The database remains the source of truth. This synchronization assumes
that lifecycle and assignment mutations use the authorized service
operations rather than direct database writes.

## Audit and Realtime Events

| Action and event type | Audited resource |
| --- | --- |
| `target.created` | Deployment target |
| `target.updated` | Deployment target |
| `target.archived` | Deployment target |
| `target.restored` | Deployment target |
| `environment.target.bound` | Environment |
| `environment.target.unbound` | Environment |

Binding audit records identify the affected environment; previous and
new target IDs are not stored in the audit record. Request IDs correlate
successful mutations with operational logs.

Workspace notifications are published only after a successful commit.
Events contain only their type and are delivered through the existing
authorized workspace channel. Publication failures are logged without
rolling back committed data.

Target and environment queries are invalidated on relevant events.
Clients synchronize authoritative state after reconnecting.

See [Audit Logging](audit-logging.md) and
[Realtime Architecture](realtime.md).

## Web Interface

Use **Deployment Targets** in workspace navigation to create, inspect
and edit target metadata or switch between active and archived targets.
Owners and administrators can manage target lifecycle actions.

Use **Projects → Project details → Environments** to assign or remove
an active target. Assignment dialogs operate on the selected
environment and require explicit confirmation.

The interface displays the selected runtime provider without claiming
that the target is reachable or deployment-ready.

## Verification

Go tests cover provider validation, workspace isolation, role checks,
slug reservation, lifecycle transitions, assignment constraints,
idempotence, audit rollback, concurrent binding versus archival,
RPC validation, session revocation and distributed event delivery.

Configure the isolated PostgreSQL and Valkey test services as described
in [Local Development](development.md), then run:

```bash
go test -count=1 -v ./internal/modules/environments \
  -run '^(TestDeploymentTarget|TestEnvironmentTargetBinding)'

go test -count=1 -v ./internal/transport/rpc \
  -run '^(TestTargetRPC|TestDistributedTargetEvents)'
```

These tests verify the management foundation, not actual Docker or
Podman connectivity.

## Next Steps

- [Encrypted secret management (#11)](https://github.com/codify-studios/swellfin/issues/11)
- [Secure agent enrollment and protocol (#35)](https://github.com/codify-studios/swellfin/issues/35)
- [Persisted health history and capability probes (#36)](https://github.com/codify-studios/swellfin/issues/36)
- [Compose workload deployment and rollback (#44)](https://github.com/codify-studios/swellfin/issues/44)

See [Architecture](architecture.md) and the [Roadmap](../ROADMAP.md).
