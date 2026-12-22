# swellfin — Development Roadmap

swellfin is an open-source platform for building, deploying and operating applications. Our first goal is to deliver a complete workflow from a Git repository to a running application, with secure workspace isolation and realtime operational feedback.

> Status: early development. This roadmap describes intended functionality, not a guarantee of delivery dates or production readiness.

[Repository](https://github.com/codify-studios/swellfin) · [Issues](https://github.com/codify-studios/swellfin/issues) · [Milestones](https://github.com/codify-studios/swellfin/milestones)

## Foundation — implemented

The initial platform foundation is in place:

- Go backend, PostgreSQL, Ent and Atlas migrations, and Valkey.
- Authentication, session management and workspace memberships with role-based access control.
- Project listing and creation, scoped to an authorized workspace.
- Centrifuge RPC and workspace events over WebSocket.
- Structured logging, request IDs and transactional audit events for project creation.
- React, Refine and shadcn-based web application with light, dark and system themes.
- Go unit and integration tests for core services, authorization, audit persistence and WebSocket project events.

Further hardening, expanded audit coverage and distributed realtime testing remain open.

## Roadmap

The six milestones are ordered by dependency. Work on documentation, testing and security can continue in parallel. GitHub Issues are the source of truth for individual task status and acceptance criteria.

### 1. Foundation & Hardening

**Goal:** establish reliable CI, secure defaults and a reproducible development environment.

- [ ] [Set up GitHub Actions CI (#1)](https://github.com/codify-studios/swellfin/issues/1)
- [ ] [Document local development and verify repository licensing (#2)](https://github.com/codify-studios/swellfin/issues/2)
- [ ] [Extend authentication and administration audit logging (#3)](https://github.com/codify-studios/swellfin/issues/3)
- [ ] [Add distributed broker and subscription refresh integration tests (#4)](https://github.com/codify-studios/swellfin/issues/4)

**Outcome:** contributors can build and verify changes; security-sensitive actions and distributed realtime behavior have explicit test coverage.

### 2. Project Management

**Goal:** complete the project lifecycle before introducing deployment resources.

- [ ] [Implement project detail RPC and UI (#5)](https://github.com/codify-studios/swellfin/issues/5)
- [ ] [Implement project editing (#6)](https://github.com/codify-studios/swellfin/issues/6)
- [ ] [Implement project archival (#7)](https://github.com/codify-studios/swellfin/issues/7)

**Outcome:** authorized users can inspect, update, archive and restore projects through a consistent UI and RPC interface.

### 3. Environments & Targets

**Goal:** define where and how applications will run.

- [ ] [Add environment management (#8)](https://github.com/codify-studios/swellfin/issues/8)
- [ ] [Implement initial deployment target type (#9)](https://github.com/codify-studios/swellfin/issues/9)

**Outcome:** projects can define isolated environments and associate them with authorized deployment targets. The first target technology will be selected as part of this milestone.

### 4. Git, Secrets & Builds

**Goal:** turn source code into immutable OCI artifacts while protecting credentials.

- [ ] [Add first Git provider integration (#10)](https://github.com/codify-studios/swellfin/issues/10)
- [ ] [Implement encrypted secret management (#11)](https://github.com/codify-studios/swellfin/issues/11)
- [ ] [Implement OCI build pipeline (#12)](https://github.com/codify-studios/swellfin/issues/12)

**Outcome:** a connected Git repository can produce an OCI image identified by its artifact digest. The initial Git provider and open-source build engine will be selected during implementation.

### 5. Deployments & Runtime

**Goal:** safely deploy and operate immutable application revisions.

- [ ] [Implement deployment lifecycle and rollback (#13)](https://github.com/codify-studios/swellfin/issues/13)
- [ ] [Add runtime workload management (#14)](https://github.com/codify-studios/swellfin/issues/14)

**Outcome:** authorized users can deploy an artifact to an environment, observe its health, perform supported workload operations and roll back to a previous revision.

### 6. Observability & Release

**Goal:** make the platform operationally useful and prepare its first public release.

- [ ] [Implement live metrics and centralized logs (#15)](https://github.com/codify-studios/swellfin/issues/15)
- [ ] [Implement workspace audit log viewer (#16)](https://github.com/codify-studios/swellfin/issues/16)
- [ ] [Prepare initial public release (#17)](https://github.com/codify-studios/swellfin/issues/17)

**Outcome:** users have access to application logs, supported metrics and authorized audit history; operators have versioned images, installation instructions and documented backup, restore and upgrade procedures.

## Initial release scope

The initial release is intended to support this workflow:

1. Sign in and select a workspace.
2. Create and configure a project.
3. Connect a Git repository and configure an environment.
4. Configure protected secrets and a deployment target.
5. Build an OCI artifact and deploy an immutable revision.
6. Observe runtime health, logs and deployment status in realtime.
7. Roll back to a previous revision when needed.

## Engineering principles

- Prefer established open-source components and narrowly scoped integrations.
- Keep authentication, authorization and workspace isolation enforced by the backend.
- Record security-sensitive changes in a centralized audit trail; never include credential or secret values.
- Commit state changes and their required audit records atomically. Notify realtime subscribers only after successful commits.
- Treat RPC responses and database state as authoritative; realtime events trigger synchronization rather than replacing authorization.
- Write all automated unit and integration tests in Go. Run formatting, linting and production builds for the web application in CI.
- Keep database changes reproducible through versioned migrations.
- Avoid committing delivery dates, release versions or infrastructure choices until their prerequisites are understood.

## Tracking progress

Use the [GitHub milestones](https://github.com/codify-studios/swellfin/milestones) to track completion and [GitHub issues](https://github.com/codify-studios/swellfin/issues) for detailed acceptance criteria. The checklist above represents the initial roadmap snapshot; update it as milestones evolve. Contributions, feedback and proposals are welcome through the repository.
