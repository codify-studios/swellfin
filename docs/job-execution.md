# Durable Job Execution

swellfin uses River OSS and PostgreSQL for durable asynchronous operation
execution.

River handles queue scheduling, execution attempts, job cancellation and
recovery. swellfin maintains its own persistent operation state independently
of River's queue retention.

## Architecture

The worker runs as a separate process from the control plane.

```mermaid
flowchart TD
    A[Application service] --> B[Shared SQL transaction]
    B --> C[(Operation state)]
    B --> D[(River job queue)]
    D --> E[Worker process]
    E --> F[Operation handler]
    F --> C
    E --> G[Reconciliation]
    G --> C
    G --> D
```

PostgreSQL is the authoritative store for operation state and queued jobs.
Valkey remains responsible for sessions and realtime infrastructure.

## Development

Apply the application migrations:

```sh
moon run backend:migrate-apply
```

Apply the River migrations:

```sh
moon run backend:jobs-migrate
```

Start the control plane:

```sh
moon run backend:dev
```

Start the worker in a separate terminal:

```sh
moon run backend:dev-worker
```

Build the worker binary:

```sh
moon run backend:build-worker
```

The resulting executable is `bin/swellfin-worker`.

## Configuration

| Environment variable | Default | Description |
| --- | --- | --- |
| `SWELLFIN_DATABASE_URL` | Required | PostgreSQL connection URL |
| `SWELLFIN_WORKER_HEALTH_ADDR` | `127.0.0.1:8081` | Worker health endpoint address |
| `SWELLFIN_WORKER_CONCURRENCY` | `4` | Maximum concurrent operations per worker process |
| `SWELLFIN_LOG_LEVEL` | Shared logging default | Logging verbosity |
| `SWELLFIN_LOG_FORMAT` | Shared logging default | Logging format |

Worker concurrency must be between 1 and 16.

The worker does not require Valkey or HTTP session configuration for the
currently implemented operation types.

## Database migrations

Application schemas are managed by Ent and versioned Atlas migrations.

River maintains its own versioned database migrations in the same PostgreSQL
database.

Apply both migration sets before starting the worker.

Migration execution is explicit. Workers validate the River migration state
rather than automatically modifying database schemas at startup.

River migration versions are tracked separately from the Atlas migration history.

## Transactional enqueueing

Operation creation and job insertion share a single PostgreSQL transaction.

The database layer exposes a shared transaction containing:

- An Ent client bound to the transaction.
- A `database/sql` transaction used by River.

If operation persistence or job insertion fails, both changes are rolled back.

Jobs become visible to workers only after the transaction commits.

## Operation model

Operations are scoped to a workspace and contain:

- Operation identifier.
- Requesting user.
- Operation kind.
- Idempotency key.
- Current status.
- Associated River job identifier.
- Attempt count and maximum attempts.
- Execution timeout.
- Execution token.
- Sanitized error code.
- Lifecycle timestamps.

Operation history remains available independently of River job retention.

Idempotency keys are unique within a workspace and operation kind. Repeating
a request by the same actor returns the existing operation. Reusing the same
key for another actor is rejected.

Operation reads, creation and cancellation currently require workspace owner
or administrator permissions.

## Operation lifecycle

```mermaid
stateDiagram-v2
    [*] --> queued
    queued --> running
    queued --> canceled
    running --> succeeded
    running --> retrying
    running --> failed
    retrying --> running
    retrying --> failed
    retrying --> canceled
    queued --> cancel_requested
    retrying --> cancel_requested
    running --> cancel_requested
    cancel_requested --> canceled
    cancel_requested --> failed
    succeeded --> [*]
    failed --> [*]
    canceled --> [*]
```

| Status | Description |
| --- | --- |
| `queued` | Operation is waiting for execution |
| `running` | A worker is executing the operation |
| `retrying` | Execution was interrupted or failed with retries remaining |
| `cancel_requested` | Cancellation has been requested |
| `succeeded` | Operation completed successfully |
| `failed` | Operation reached a terminal failure |
| `canceled` | Cancellation has been acknowledged |

Terminal operation states are preserved.

Reconciliation can also mark nonterminal operations as failed when their
associated queue state is missing or inconsistent.

## Execution and retries

The initial operation type is an internal `noop` operation used to verify
the execution infrastructure.

The current execution policy includes:

- Three maximum attempts.
- A 30-second operation execution timeout.
- A one-minute River job timeout.
- A two-minute stuck-job rescue threshold.

These limits apply to the initial operation implementation. Future operation
types may require different execution policies.

Each execution attempt receives a unique execution token. Results from outdated
attempts cannot overwrite the state of a newer execution.

A completed operation is not executed again when its job is redelivered.

River provides at-least-once execution. Execution tokens protect operation
state but do not guarantee exactly-once external side effects. Future build,
deployment and provider handlers must be independently idempotent and capable
of reconciling external state.

## Cancellation

Cancellation updates the operation and its associated River job within the
same PostgreSQL transaction.

Queued operations can be canceled immediately.

Running operations enter `cancel_requested` until the worker acknowledges
cancellation. Handlers must respect context cancellation.

Repeated cancellation requests are idempotent.

Cancellation does not automatically undo external side effects.

## Reconciliation

The worker periodically compares persistent operation state with River job
state.

Reconciliation handles:

- Missing jobs.
- Discarded jobs.
- Interrupted executions.
- Unfinished cancellation requests.
- Inconsistent terminal queue states.

The current reconciliation interval is 30 seconds.

Operations have a 30-second grace period before becoming eligible for
reconciliation. Candidates are processed in cursor-based batches of up to
50 operations per normal iteration.

Database row locks protect operation state against concurrent updates.

River remains responsible for rescuing stuck queue jobs. The application
reconciler does not independently start duplicate executions.

An inconsistent or missing job must not be interpreted as a successful
application operation.

## Health and readiness

The worker exposes two HTTP endpoints:

```sh
curl -i http://127.0.0.1:8081/healthz
curl -i http://127.0.0.1:8081/readyz
```

- `/healthz`: process liveness.
- `/readyz`: worker readiness and PostgreSQL connectivity.

Readiness returns HTTP 503 during initialization, shutdown or database
unavailability.

Health responses do not expose internal database errors.

The health listener binds to loopback by default. It should not be exposed
as a public application API.

## Graceful shutdown

The worker handles SIGINT and SIGTERM.

During shutdown:

1. Readiness is disabled.
2. Reconciliation is stopped.
3. River stops fetching new jobs.
4. Running jobs receive up to 20 seconds to finish.
5. Remaining jobs receive context cancellation.
6. The worker waits up to another 10 seconds for termination.

An interrupted execution is made available again without consuming its
retry budget.

The database connection is closed after the worker has stopped. If a
worker cannot be stopped within the shutdown deadline, the process exits
with an error and River recovery handles abandoned queue jobs.

Deployment environments should provide sufficient termination grace time
for this shutdown procedure.

## Security

Queue arguments contain operation identifiers rather than credentials,
secret values or arbitrary executable payloads.

Workspace authorization is enforced by application services.

River jobs are internal infrastructure and are not directly exposed through
the public API.

Operation errors and logs must not contain credentials or secret values.

## Testing

Run the operation and queue integration tests with an isolated test database:

```sh
set -a
. ./.env
set +a

: "${SWELLFIN_TEST_DATABASE_URL:?Test database URL missing}"

go test -count=1 -v \
  ./internal/platform/database \
  ./internal/platform/jobs \
  ./internal/modules/operations \
  ./internal/bootstrap
```

Run concurrency-sensitive tests with the race detector:

```sh
go test -race -count=1 -v \
  ./internal/platform/database \
  ./internal/platform/jobs \
  ./internal/modules/operations \
  ./internal/bootstrap
```

Tests cover transactional enqueueing, rollback, authorization, duplicate
delivery, concurrent execution, cancellation, retry handling, simulated
crash recovery, worker interruption and restart, reconciliation and health
endpoints.

The CI workflow applies both migration sets before running integration tests.

## Current limitations

This milestone establishes the internal execution infrastructure.

Public operation RPCs, frontend operation views, build execution and deployment
handlers are not part of the current implementation.

Crash recovery tests simulate inconsistent persisted states. Controlled worker
interruption and replacement are tested against River directly. Abrupt process
termination and recovery across a complete application deployment require
additional end-to-end testing.
