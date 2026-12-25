# Audit Logging

## Purpose

swellfin records security-relevant operations and administrative
changes to provide accountability and traceability.

Audit events are persisted in PostgreSQL and are separate from
operational structured logs.

## Supported Events

| Action | Actor | Resource | Scope |
| --- | --- | --- | --- |
| `auth.login` | User | User | Global |
| `auth.logout` | User | User | Global |
| `setup.completed` | System | User | Workspace |
| `project.created` | User | Project | Workspace |
| `project.updated` | User | Project | Workspace |
| `project.archived` | User | Project | Workspace |
| `project.restored` | User | Project | Workspace |
| `project.deleted` | User | Project | Workspace |
| `environment.created` | User | Environment | Workspace |
| `environment.updated` | User | Environment | Workspace |
| `environment.archived` | User | Environment | Workspace |
| `environment.restored` | User | Environment | Workspace |
| `environment.deleted` | User | Environment | Workspace |
| `target.created` | User | Deployment target | Workspace |
| `target.updated` | User | Deployment target | Workspace |
| `target.archived` | User | Deployment target | Workspace |
| `target.restored` | User | Deployment target | Workspace |
| `environment.target.bound` | User | Environment | Workspace |
| `environment.target.unbound` | User | Environment | Workspace |
| `secret.created` | User | Secret | Workspace |
| `secret.value.updated` | User | Secret | Workspace |
| `secret.disabled` | User | Secret | Workspace |
| `secret.enabled` | User | Secret | Workspace |
| `secret.deleted` | User | Secret | Workspace |
| `secret.key.rewrapped` | System (maintenance CLI) | Secret version | Workspace |

Workspace membership changes and additional administrative
operations must introduce corresponding audit events alongside
their implementation.

## Event Structure

An audit event contains:

- Unique event ID
- Actor type
- Optional actor ID
- Action
- Resource type
- Resource ID
- Optional workspace ID
- Outcome
- Optional request ID
- Creation timestamp

Audit event creation is controlled exclusively by the backend.

Audit events store internal resource identifiers independently
of the lifecycle of the corresponding application resource.

## Request Correlation

HTTP and RPC requests receive server-generated request IDs.

Client-provided request IDs are not trusted as authoritative
identifiers.

Request IDs allow operational logs and persisted audit events
to be correlated.

Realtime publication logs associated with an RPC mutation use
the same request ID.

## Consistency and Failure Handling

### Database Operations

Initial setup, project mutations, environment mutations, deployment
target mutations and secret lifecycle/rewrapping mutations persist their required audit events within the same
database transaction.

If audit persistence fails, the operation must be rolled back.

Realtime notifications are published only after the database
transaction has successfully committed.

Publication failures do not roll back committed application
state or persisted audit events.

### Project Management

Project creation records a `project.created` audit event.

Changes to active project metadata record a `project.updated`
audit event.

Project creation and update authorization require an existing
workspace membership with the owner, admin or member role.

Project archival records a `project.archived` audit event.

Project restoration records a `project.restored` audit event.

Project archival and restoration require an existing workspace
membership with the owner or admin role.

Permanent project deletion records a `project.deleted` audit event.

Permanent deletion requires the owner role, an archived project
and successful confirmation of the project slug. Projects must
not contain any active or archived environments or directly associated secrets.

Project mutation audit events contain the authenticated actor,
workspace and project identifiers.

Previous and updated metadata values are not included in
the audit event.

The deletion confirmation slug is not persisted as part of the
audit event.

Updates that do not change normalized project metadata are
treated as no-op operations.

Archiving an already archived project and restoring an already
active project are also treated as no-op operations.

No-op operations do not modify timestamps, create audit events
or publish realtime notifications.

Unauthorized, invalid and conflicting project mutations do
not create successful audit events.

Archived projects cannot be edited until they are restored.

Reading active or archived project lists and project details
does not create audit events.

### Project Deletion and Audit History

Permanent project deletion removes the project record, not its
existing audit history.

The deletion audit event is persisted within the same transaction
that removes the project.

If audit persistence fails, the project deletion is rolled back.

A project may retain historical audit events after its database
record no longer exists.

Reusing a deleted project's slug creates a new project identifier.
The previous project's audit events remain associated with the
original resource identifier.

Repeated deletion requests cannot create additional successful
deletion audit events.

See [Project Lifecycle](project-lifecycle.md) for lifecycle
rules, permissions and state transitions.

### Environment Management

Environment mutations record the corresponding `environment.created`,
`environment.updated`, `environment.archived`, `environment.restored`
or `environment.deleted` audit event within the mutation transaction.

Audit events use resource type `environment` and contain the
authenticated actor, workspace and environment identifiers. They
do not store the parent project identifier, metadata values or
deletion confirmation slug.

Creation and updates require the owner, admin or member role.
Archival and restoration require the owner or admin role. Permanent
deletion requires the owner role, an archived environment and exact
slug confirmation and no directly associated secrets. All environment mutations require an active parent
project.

Reads, rejected mutations and unchanged metadata or lifecycle states
do not create successful audit events. Audit persistence failure rolls
back the corresponding mutation.

Permanent environment deletion preserves existing audit history.
Reusing a deleted environment's slug creates a new resource identifier.

See [Environment Lifecycle](environment-lifecycle.md) for details.

### Deployment Target Management

Target mutations use the resource type `deployment_target` and record
`target.created`, `target.updated`, `target.archived` or
`target.restored`. Successful assignment or replacement of an
environment target records `environment.target.bound`; removal records
`environment.target.unbound`. Binding events use resource type
`environment` and the environment identifier, not the target identifier.

Each event contains the actor, workspace and affected resource IDs,
success outcome and, for RPC requests, the server-generated request ID.
The existing audit schema does not record previous/new target IDs or
configuration diffs on binding events. No endpoints, credential values,
provider configuration or raw request bodies are stored.

Only workspace owners and administrators may mutate targets or bindings.
Binding changes require an active project and environment; a target
must belong to the same workspace and be active. A referenced target
cannot be archived, including when its referencing environment is
archived. Rejected requests and no-op changes do not create successful
audit events.

Audit persistence failure rolls back the state change, and no event is
published. Broker failures after commit do not roll back either the
mutation or its audit record.

See [Deployment Targets](deployment-targets.md) for lifecycle and
binding behavior.

### Secret Management

Secret creation, value replacement, disabling, re-enablement and confirmed
permanent deletion record the corresponding `secret.*` event within the
mutation transaction. The resource type is `secret` and the resource ID is
the secret UUID, independently of workspace, project or environment scope.
The authenticated actor, workspace, success outcome and server-generated
request ID are recorded. The request ID is required for these events.

The maintenance CLI records `secret.key.rewrapped` with resource type
`secret_version`, the affected version UUID and a system actor (without a
user actor ID). The wrapping metadata change and audit event commit
atomically. Each changed version has one event; unchanged versions do not.
Rewrapping does not create a new value version or a user-facing value-change
notification.

Metadata reads and version history do not create mutation audit events.
Unchanged disable/enable requests, rejected requests and rolled-back
transactions create no successful mutation event. Every successful value
replacement creates a new version even if the supplied value is identical.

Audit records do not include secret names, plaintext, encoded request
values, ciphertext, wrapped data keys, master keys, provider tokens or
deletion confirmation names. Permanent secret deletion removes its metadata
and versions without deleting historical audit records. A reused name is
associated with a new secret UUID.

See [Secret Management](secret-management.md) for permissions, encryption
and key maintenance.

### Authentication

Login follows this sequence:

1. Validate credentials.
2. Renew and persist the session.
3. Persist the audit event.
4. Return the session cookie.

If audit persistence fails, login is rejected and session
cleanup is attempted.

Logout follows this sequence:

1. Destroy the session.
2. Attempt to persist the audit event.
3. Complete logout.

An audit storage failure must not prevent a successfully
destroyed session from being logged out. The failure is
reported through structured operational logging.

PostgreSQL and Valkey do not share an atomic transaction.
Authentication auditing therefore uses compensating cleanup
rather than distributed transactions.

### Failed Authentication

Invalid credentials are reported through structured warning
logs.

Rate-limit violations use rate-limited operational logging.

Failed authentication attempts do not currently create
persistent audit events.

## Sensitive Information

The following data must never be included in audit events:

- Passwords and password hashes
- Session tokens
- API credentials
- Secret values, including Base64-encoded values
- Secret ciphertext, wrapped data keys, master keys, keyring contents and external provider tokens
- Authorization headers
- Raw request or response bodies

Audit events should use internal resource identifiers instead
of unnecessary personal information.

## Access Control

Audit events are not currently exposed through a public API.

The intended access policy for future audit interfaces is:

- Workspace owners and administrators may access audit events
  belonging to their workspace.
- Workspace members and viewers cannot access the audit log.
- Global authentication events must not be exposed through
  workspace-level permissions.
- Global audit access requires a separate privileged
  authorization mechanism.

Authorization and workspace isolation must be enforced by
the backend.

Future audit interfaces must support historical resource
identifiers even when the corresponding resource has been
deleted.

## Retention

The proposed default retention period is 90 days.

Retention should become configurable and must be implemented
before production use.

Automatic expiration and scheduled deletion are not currently
implemented.

Until retention management is available, audit events remain
stored in PostgreSQL.

Project and environment archival, restoration and permanent deletion, as
well as permanent secret deletion, do not delete existing audit events.

## Integrity

Audit events are append-only through application operations.

Modification and deletion must not be exposed through regular
application endpoints.

Database administrators retain direct database access.
The current audit implementation is not tamper-proof.

## Testing

Audit functionality is covered by Go unit and integration tests:

- Event validation
- Request ID generation and correlation
- Authentication auditing
- Session failure handling
- Transactional setup auditing
- Transactional project creation auditing
- Transactional project update auditing
- Transactional project archival auditing
- Transactional project restoration auditing
- Transactional permanent project deletion auditing
- Preservation of audit history after project deletion
- Transaction rollback on audit persistence failure
- Workspace isolation
- Absence of successful audit events for rejected mutations
- Absence of audit events for unchanged project metadata
- Absence of duplicate audit events for unchanged lifecycle states
- Concurrent project archival
- Concurrent project deletion
- Concurrent project deletion and restoration
- Audit persistence before realtime publication
- Correlation of project deletion, audit and publication logs
- Transactional environment mutation auditing and rollback
- Preservation of environment audit history after deletion
- Environment authorization, no-op behavior and request correlation
- Target and environment binding audit validation, transaction rollback and request correlation
- No additional audit events for unchanged target metadata, lifecycle or assignments
- Concurrent target archival and environment binding
- Cross-workspace target isolation and preservation of committed state when publication fails
- Secret action validation, scope and role isolation, transactional audit rollback, request correlation and redaction
- Secret version rewrapping with system audit events and rollback on audit failure
- Secret lifecycle no-ops, preserved history after deletion and post-commit private publication failure

Integration tests must use an isolated test database.
