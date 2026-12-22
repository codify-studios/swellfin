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
- Request ID
- Creation timestamp

Audit event creation is controlled exclusively by the backend.

## Request Correlation

HTTP and RPC requests receive server-generated request IDs.

Client-provided request IDs are not trusted as authoritative
identifiers.

Request IDs allow operational logs and persisted audit events
to be correlated.

## Consistency and Failure Handling

### Database Operations

Operations such as initial setup and project creation persist
their audit events within the same database transaction.

If audit persistence fails, the operation must be rolled back.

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
- Secret values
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

## Retention

The proposed default retention period is 90 days.

Retention should become configurable and must be implemented
before production use.

Automatic expiration and scheduled deletion are not currently
implemented.

Until retention management is available, audit events remain
stored in PostgreSQL.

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
- Transaction rollback
- Workspace isolation

Integration tests must use an isolated test database.
