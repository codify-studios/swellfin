<p align="center">
  <img src="apps/web/public/swellfin-favicon.png" alt="swellfin" width="80" />
</p>

<h1 align="center">swellfin</h1>

<p align="center">
  Open-source application delivery and operations platform.
</p>

<p align="center">
  <a href="ROADMAP.md">Roadmap</a> ·
  <a href="https://github.com/codify-studios/swellfin/issues">Issues</a> ·
  <a href="https://github.com/codify-studios/swellfin/milestones">Milestones</a> ·
  <a href="LICENSE">AGPL-3.0</a>
</p>

## Overview

swellfin is being built to simplify the lifecycle of self-hosted applications, from source code to running workloads. It brings project organization, deployment configuration and operational visibility together in a workspace-oriented platform.

The goal is a single workflow for connecting a Git repository, building an OCI artifact, deploying it to an environment and monitoring its runtime state.

> **Development status:** swellfin is in early development. The platform foundation is available, but application builds, deployments and runtime operations are not yet implemented. It is not ready for production use.

## Current capabilities

- **Authentication and sessions** — account sign-in, session validation and sign-out.
- **Workspaces and roles** — isolated workspaces with owner, admin, member and viewer roles.
- **Project management** — authorized project listing and creation, with workspace-scoped identifiers.
- **Realtime communication** — Centrifuge RPC and workspace events over WebSocket.
- **Logging and audit** — structured logging with request IDs and transactional audit events for project creation.
- **Web interface** — responsive workspace navigation, project views and light, dark and system themes.

## Technology stack

| Area | Technology |
| --- | --- |
| Backend | Go |
| Database | PostgreSQL, Ent, Atlas |
| Cache and sessions | Valkey |
| Realtime | Centrifuge |
| Web application | TypeScript, React, Refine, Vite |
| UI | shadcn/ui, Tailwind CSS, Base UI |
| Tooling | Moon, pnpm |
| Automated testing | Go unit and integration tests |

## Architecture

The web application uses HTTP for authentication and a persistent WebSocket connection for application RPC and realtime workspace events. The Go backend validates sessions and enforces authorization before accessing workspace resources. PostgreSQL stores persistent application data and audit events, while Valkey supports sessions and realtime messaging.

State-changing operations write their required audit events in the same database transaction. Realtime notifications are sent after a successful commit; clients reload authoritative state when needed.

## Repository structure

```text
apps/web/        React web application
cmd/             Server, administration CLI and migration entry points
internal/        Backend modules, platform services and transports
db/migrations/   Versioned database migrations
deploy/compose/  Local infrastructure configuration
scripts/         Development and maintenance scripts
```

## Local development

Use the toolchain versions configured in the repository. Development requires Go, Node.js, pnpm, Moon, Atlas, PostgreSQL and Valkey.

```bash
git clone https://github.com/codify-studios/swellfin.git
cd swellfin

go mod download
pnpm install
test -e .env || cp .env.example .env
```

Review `.env` and configure the local PostgreSQL and Valkey connections. Use the infrastructure configuration under `deploy/compose/` to provision the required services. Keep real credentials out of version control.

Once the database is running and `.env` contains a valid local database URL, apply the migrations:

```bash
(
  set -a
  . ./.env || exit 1
  set +a
  atlas migrate apply --env local
)
```

For a new installation, inspect the administration CLI setup command to configure the initial account and workspace:

```bash
go run ./cmd/cli setup --help
```

Start the backend and web application in separate terminals:

```bash
moon run backend:dev
```

```bash
pnpm --dir apps/web dev
```

Open the address printed by Vite. The development web server proxies authentication and WebSocket requests to the Go backend.

### Quality checks

Backend:

```bash
moon run backend:format
moon run backend:lint
moon run backend:test
```

Web application:

```bash
cd apps/web
pnpm format
pnpm lint:ci
pnpm build
```

All automated unit and integration tests are written in Go. Integration tests require the configured PostgreSQL and Valkey services. Use a separate, migrated test database, not the development or production database. Tests requiring external services may be skipped when their environment variables are absent.

## Roadmap

| Milestone | Focus |
| --- | --- |
| Foundation & Hardening | CI, security, testing and developer documentation |
| Project Management | Project details, editing and archival |
| Environments & Targets | Environment management and deployment connectivity |
| Git, Secrets & Builds | Source control, protected configuration and OCI builds |
| Deployments & Runtime | Deployment lifecycle, rollback and workload management |
| Observability & Release | Logs, metrics, audit history and initial release |

See the [full roadmap](ROADMAP.md) for individual issues and planned outcomes. Detailed acceptance criteria and current progress are tracked in [GitHub Issues](https://github.com/codify-studios/swellfin/issues) and [Milestones](https://github.com/codify-studios/swellfin/milestones).

## Contributing

Contributions and feedback are welcome. Discuss larger architectural changes in a GitHub issue before implementing them. Keep changes focused, include relevant Go tests and run the quality checks before opening a pull request.

Please avoid reporting sensitive security details or credentials in public issues. Use the repository's private vulnerability reporting feature if available, or request a private reporting channel without disclosing the vulnerability publicly.

## License

swellfin is licensed under the GNU Affero General Public License v3.0 (AGPL-3.0). See [LICENSE](LICENSE) for the full license text.

---

<p align="center">
  Made with ❤️ by <a href="https://github.com/codify-studios">codifyStudios</a>
</p>
