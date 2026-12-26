<p align="center">
  <img src="apps/web/public/swellfin-favicon.png" alt="swellfin" width="80" />
</p>

<h1 align="center">swellfin</h1>

<p align="center">
  Open-source application delivery and operations platform.
</p>

<p align="center">
  <a href="https://github.com/codify-studios/swellfin/actions/workflows/ci.yml"><img src="https://github.com/codify-studios/swellfin/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI" /></a>
</p>

<p align="center">
  <a href="docs/development.md">Documentation</a> ·
  <a href="ROADMAP.md">Roadmap</a> ·
  <a href="https://github.com/codify-studios/swellfin/issues">Issues</a> ·
  <a href="CONTRIBUTING.md">Contributing</a> ·
  <a href="LICENSE">AGPL-3.0</a>
</p>

## Overview

swellfin is being built to simplify the lifecycle of self-hosted applications, from source code to running workloads. It brings project organization, deployment configuration and operational visibility together in a workspace-oriented platform.

The goal is a single workflow for connecting a Git repository, building an OCI artifact, deploying it to an environment and monitoring its runtime state.

> **Development status:** swellfin is in early development. The platform foundation, project and environment management, deployment target configuration, encrypted secret management and durable asynchronous job execution are available. Runtime agent connectivity, application builds, deployments and runtime operations are not yet implemented. It is not ready for production use.

## Current capabilities

- **Authentication and sessions** — account sign-in, session validation and sign-out.
- **Workspaces and roles** — isolated workspaces with owner, admin, member and viewer roles.
- **Project management** — authorized project listing, creation, details and metadata editing, with workspace-scoped identifiers.
- **Project lifecycle** — reversible archival and restoration, archived project views, read-only archived metadata, workspace-scoped slug reservation and guarded permanent deletion.
- **Environment management** — project-scoped environment metadata, active and archived views, role-based lifecycle operations and explicitly confirmed permanent deletion.
- **Deployment targets** — workspace-scoped Docker Engine and Podman target records, authorized environment assignment, archival and restoration. Host connectivity and health checks are planned separately.
- **Secret management** — workspace-, project- and environment-scoped encrypted, versioned secrets; local keyring or optional OpenBao Transit; privileged write-only management, key rotation and explicit deletion. Secret delivery to builds and workloads is planned separately.
- **Durable job execution** — PostgreSQL-backed River queues, atomic operation enqueueing, persistent execution state, bounded retries, cancellation, reconciliation and a separately runnable worker process.
- **Realtime communication** — Centrifuge RPC and distributed workspace events over WebSocket, with automatic client state synchronization.
- **Logging and audit** — structured logging with request IDs, authentication auditing and transactional audit events for setup, project, environment and deployment target mutations, including target assignments, and secret lifecycle and wrapping-key changes.
- **Web interface** — responsive workspace navigation, active and archived project views, project detail pages with environment management, workspace deployment target management, scoped secret management and light, dark and system themes.
- **Continuous integration** — backend and frontend quality checks, isolated Go integration tests, vulnerability scanning and protected main-branch workflows.

## Technology stack

| Area | Technology |
| --- | --- |
| Backend | Go |
| Database | PostgreSQL, Ent, Atlas |
| Cache and sessions | Valkey |
| Durable jobs | River OSS, PostgreSQL |
| Realtime | Centrifuge |
| Secret encryption | AES-256-GCM envelope encryption; local keyring or OpenBao Transit |
| Web application | TypeScript, React, Refine, Vite |
| UI | shadcn/ui, Tailwind CSS, Base UI |
| Client state | TanStack Query |
| Tooling | Moon, pnpm |
| Automated testing | Go unit and integration tests |
| Continuous integration | GitHub Actions, Dependabot, govulncheck, pnpm audit |

## Architecture

The web application uses HTTP for authentication and a persistent WebSocket connection for application RPC and realtime workspace events.

The Go backend validates sessions and enforces authorization before accessing workspace resources. PostgreSQL stores authoritative application data and audit events, while Valkey supports sessions and distributed realtime messaging.

Asynchronous operations are persisted in PostgreSQL and enqueued transactionally through River. A separate Go worker executes jobs, handles retries and cancellation, and reconciles operation state. See [Durable Job Execution](docs/job-execution.md).

Database mutations that require audit records persist those records in the same transaction as the state change. Realtime notifications are sent after successful commits.

Clients subscribe to workspace channels and reload authoritative state when notified of changes. Additional project- or environment-specific WebSocket connections are not required.

Projects and environments can be archived and restored without losing their metadata or reserved slugs. Workspace owners can permanently delete archived resources with exact slug confirmation. Projects cannot be deleted while any environments or project-scoped secrets remain. Environments cannot be deleted while scoped secrets remain. These safeguards include disabled secrets.

Environments provide logical organization within a project and can be assigned to an active deployment target in the same workspace. Docker Engine and Podman are selectable target providers; registrations do not connect to a host or indicate readiness. Referenced targets cannot be archived until all environment assignments are removed. Runtime connectivity, capability checks, builds and workloads are not yet implemented.

Recoverable secret values are encrypted under versioned, context-bound envelopes; master wrapping keys stay outside PostgreSQL. Only workspace owners and administrators may manage secret metadata and values, with owner-only confirmed deletion. Stored values are never returned by application RPC. Secret changes use a separate privileged realtime channel.

See [Realtime Architecture](docs/realtime.md), [Project Lifecycle](docs/project-lifecycle.md), [Environment Lifecycle](docs/environment-lifecycle.md), [Deployment Targets](docs/deployment-targets.md), [Secret Management](docs/secret-management.md) and [Audit Logging](docs/audit-logging.md) for additional information.

## Repository structure

```text
.github/         CI workflows and dependency update configuration
apps/web/        React web application
cmd/             Server, worker, administration CLI and migration entry points
db/migrations/   Versioned database migrations
deploy/compose/  Local infrastructure configuration
docs/            Project documentation
internal/        Backend modules, platform services and transports
scripts/         Development and maintenance scripts
```

## Local development

Use the toolchain versions defined in [`.prototools`](.prototools). Install Go, Node.js, pnpm, Moon, Atlas and Docker Compose before starting. PostgreSQL and Valkey are provided by the local Compose configuration.

### Quick start

```bash
git clone https://github.com/codify-studios/swellfin.git
cd swellfin

go mod download
pnpm install --frozen-lockfile
test -e .env || cp .env.example .env
```

Review `.env` and configure the local services. For plain HTTP development only, set `SWELLFIN_SESSION_COOKIE_SECURE=false` if necessary. Keep real credentials out of version control.

Initialize a local encryption keyring once, outside the repository:

```bash
mkdir -p "$HOME/.config/swellfin/keys"
chmod 700 "$HOME/.config/swellfin/keys"

go run ./cmd/cli secrets keyring init \
  --file "$HOME/.config/swellfin/keys/keyring.json" \
  --key-id swellfin-local
```

Set `SWELLFIN_SECRETS_PROVIDER=local` and set
`SWELLFIN_SECRETS_KEYRING_FILE` to the keyring's absolute path in the ignored
`.env` file before starting the backend. Reuse an existing valid keyring
rather than initializing a replacement. The CLI refuses to overwrite an
existing file. See [Secret Management](docs/secret-management.md) for optional
OpenBao configuration, rotation and recovery.

Start the infrastructure and apply the database migrations:

```bash
docker compose --env-file .env \
  -f deploy/compose/compose.dev.yml \
  up -d --wait --wait-timeout 120

moon run backend:migrate-apply
moon run backend:jobs-migrate
```

Initialize the first owner and workspace on a new database:

```bash
go run ./cmd/cli setup \
  --email owner@example.com \
  --name "Local Owner" \
  --workspace "Local Workspace" \
  --slug local
```

Start the backend, worker and web application in separate terminals:

```bash
moon run backend:dev
```

```bash
moon run backend:dev-worker
```

```bash
moon run web:dev
```

Open the address printed by Vite and sign in with the account created during setup.

For detailed configuration, database migrations, the dedicated integration-test stack and troubleshooting, see the [Local Development Guide](docs/development.md).

### Quality checks

From the repository root:

```bash
moon run backend:format
moon run backend:lint
moon run backend:test
pnpm --dir apps/web check
```

All automated unit and integration tests are written in Go.

The frontend is checked through formatting, linting, TypeScript compilation and production builds.

Integration tests requiring PostgreSQL or Valkey can be skipped if their environment variables are not configured. The real OpenBao TLS integration test can be run with `bash scripts/test-openbao.sh` (Docker or Podman, OpenSSL, curl and Go required); it uses an isolated disposable instance. For complete coverage, use the [isolated integration-test environment](docs/development.md#isolated-integration-tests).

## Roadmap

| Milestone | Focus |
| --- | --- |
| Foundation & Hardening | CI, security, testing and developer documentation |
| Project Management | Project details, editing, archival and permanent deletion |
| Environments & Targets | Environment management, targets, secrets, jobs and deployment connectivity |
| Git & OCI Builds | Source control, notifications and isolated OCI builds |
| Deployments & Runtime | Deployment lifecycle, rollback and workload management |
| Observability & Release | Logs, metrics, audit history, frontend polish and initial release |
| Kubernetes & GitOps | Kubernetes, K3s, Flux and Cloud Native Buildpacks |
| External Platform Integrations | Dokploy and Coolify |
| Advanced Runtime Integrations | CapRover, Nomad and stronger isolation |

See the [full roadmap](ROADMAP.md) for individual issues and planned outcomes.

Detailed acceptance criteria and current progress are tracked in [GitHub Issues](https://github.com/codify-studios/swellfin/issues) and [Milestones](https://github.com/codify-studios/swellfin/milestones).

## Documentation

| Guide | Description |
| --- | --- |
| [Local Development](docs/development.md) | Environment setup, migrations, tests and development commands |
| [Project Lifecycle](docs/project-lifecycle.md) | Project states, permissions, archival, restoration and deletion |
| [Environment Lifecycle](docs/environment-lifecycle.md) | Project-scoped environments, permissions, lifecycle and deletion dependencies |
| [Deployment Targets](docs/deployment-targets.md) | Provider catalog, target lifecycle, permissions and environment assignment |
| [Secret Management](docs/secret-management.md) | Encrypted scopes, providers, key rotation, access control, backup and recovery |
| [Durable Job Execution](docs/job-execution.md) | River migrations, operation lifecycle, retries, cancellation, worker recovery and health checks |
| [Architecture](docs/architecture.md) | Delivery platform architecture and engineering decisions |
| [Realtime Architecture](docs/realtime.md) | WebSocket RPC, workspace subscriptions and distributed event delivery |
| [Audit Logging](docs/audit-logging.md) | Audit events, request correlation, consistency and retention |
| [Contributing](CONTRIBUTING.md) | Engineering conventions, branches, commits and pull requests |
| [Security Policy](SECURITY.md) | Private vulnerability reporting and security practices |
| [Development Roadmap](ROADMAP.md) | Planned capabilities and upcoming milestones |

## Contributing

Contributions and feedback are welcome. Discuss larger changes in a GitHub issue before implementing them, keep pull requests focused and run the quality checks before requesting a merge.

Read the [contribution guidelines](CONTRIBUTING.md) for details. Report security vulnerabilities privately according to the [security policy](SECURITY.md), not through public issues.

## License

swellfin is licensed under the GNU Affero General Public License v3.0 (AGPL-3.0). See [LICENSE](LICENSE) for the full license text.

---

<p align="center">
  Made with ❤️ by <a href="https://github.com/codify-studios">codifystudios</a>
</p>
