# swellfin — Development Roadmap

swellfin is an open-source, self-hostable application delivery and operations platform. Its goal is to provide a complete workflow from source code or a prebuilt OCI image to a running application across different deployment targets, with secure workspace isolation and realtime operational feedback.

> Status: early development. This roadmap describes intended functionality, not a guarantee of delivery dates or production readiness.

[Repository](https://github.com/codify-studios/swellfin) · [Issues](https://github.com/codify-studios/swellfin/issues) · [Milestones](https://github.com/codify-studios/swellfin/milestones) · [Architecture](docs/architecture.md)

## Foundation — implemented

- Go backend, PostgreSQL, Ent, Atlas migrations and Valkey.
- HTTP authentication, session management and workspace memberships with role-based access control.
- Project creation, listing, details, editing, archival, restoration and safe permanent deletion.
- Project-scoped environment management, including the environment lifecycle.
- Workspace-owned Docker Engine and Podman target metadata, lifecycle and explicit environment bindings.
- Versioned, scoped encrypted secret storage, local keyring and OpenBao Transit wrapping providers, privileged secret lifecycle and key rotation maintenance.
- Durable PostgreSQL-backed River jobs, transactional enqueueing, persistent operation state, retries, cancellation, reconciliation and a separate worker process.
- Centrifuge RPC and workspace events over WebSocket, including distributed event delivery and authorization refresh.
- Structured logging, server-generated request IDs and transactional audit events for project, environment and target mutations, including environment-to-target assignments, and secret lifecycle and wrapping-key changes.
- Authentication and initial setup audit logging.
- React, Refine and shadcn-based web application with light, dark and system themes.
- GitHub Actions CI, dependency monitoring, vulnerability checks and Go unit and integration tests.
- Development, contribution and security documentation.

Additional administrative and membership audit logging, deployment infrastructure, build execution and runtime operations remain open.

## Release priorities

| Priority | Scope |
| --- | --- |
| P0 — Initial release | Docker and Podman, including Compose; Dockerfile/Containerfile, Compose source builds, Railpack and prebuilt OCI images; secure agents, durable jobs, Git integration, delivery automation and operational visibility |
| P1 — Integrations | Kubernetes/K3s, optional Flux GitOps, Cloud Native Buildpacks, Dokploy and Coolify |
| P2 — Advanced integrations | CapRover, Nomad and stronger multi-tenant execution isolation |

Dockerfile and Compose support are mandatory initial-release requirements. Railpack is an additional convenience, not a replacement for existing build definitions.

## Roadmap

The following nine milestones are ordered by implementation dependencies and release priorities. Documentation, testing and security work can continue in parallel.

Checkboxes describe the currently known implementation progress. GitHub Issues remain authoritative for issue state and detailed acceptance criteria. Issue links and checkboxes reflect the latest roadmap synchronization.

### 1. Foundation & Hardening

**Goal:** establish reliable CI, secure defaults and a reproducible development environment.

- [x] [Set up GitHub Actions CI (#1)](https://github.com/codify-studios/swellfin/issues/1)
- [x] [Document local development and verify repository licensing (#2)](https://github.com/codify-studios/swellfin/issues/2)
- [ ] [Extend authentication and administration audit logging (#3)](https://github.com/codify-studios/swellfin/issues/3)
  - [x] Record authentication and initial setup events.
  - [x] Correlate authentication audit events using server-generated request IDs.
  - [ ] Implement and audit workspace administration and membership changes.
  - [ ] Verify authorization, last-owner protection and transactional audit rollback.
- [x] [Add distributed broker and subscription refresh integration tests (#4)](https://github.com/codify-studios/swellfin/issues/4)

**Outcome:** contributors can build and verify changes; security-sensitive actions and distributed realtime behavior have explicit test coverage.

### 2. Project Management

**Goal:** complete the project lifecycle before introducing deployment resources.

- [x] [Implement project detail RPC and UI (#5)](https://github.com/codify-studios/swellfin/issues/5)
- [x] [Implement project editing (#6)](https://github.com/codify-studios/swellfin/issues/6)
- [x] [Implement project archival (#7)](https://github.com/codify-studios/swellfin/issues/7)
- [x] Implement safe permanent project deletion. Tracking:  [#26](https://github.com/codify-studios/swellfin/issues/26) (closed), [#29](https://github.com/codify-studios/swellfin/issues/29) (closed).

**Outcome:** authorized users can inspect, update, archive, restore and permanently delete eligible projects through a consistent UI and RPC interface.

### 3. Environments & Targets

**Priority:** P0

**Goal:** define where applications run, how targets are connected and which operations they support.

- [x] [Add environment management (#8)](https://github.com/codify-studios/swellfin/issues/8)
- [x] [Implement initial deployment target type (#9)](https://github.com/codify-studios/swellfin/issues/9)
  - [x] Define a provider-independent, workspace-scoped target model and Docker/Podman provider catalog.
  - [x] Support explicit environment-to-target bindings and protect referenced targets from archival.
  - [x] Implement authorized target management, audit events, realtime updates and Go integration tests.
  - Secret storage is implemented in #11. Host credential consumption, agent connectivity and health/capability probes remain part of the future #35 and #36 work. See [Deployment Targets](docs/deployment-targets.md).
- [x] [Implement encrypted secret management (#11)](https://github.com/codify-studios/swellfin/issues/11)
  - Workspace, project and environment scopes; versioned AES-256-GCM envelope encryption, write-only values, role restrictions, redaction and transactional audit events.
  - Local keyring and optional OpenBao Transit with verified TLS; key versioning, bounded rewrapping, provider migration and documented backup/recovery. Live OpenBao integration and simulated rotation tests.
  - See [Secret Management](docs/secret-management.md). The implementation provides the storage foundation; agent token hashing, runtime credential consumption, further transport crypto agility and downstream redaction must be verified with their respective integrations.
  - Future optional HashiCorp Vault provider compatibility remains a separate integration, not current support.
- [x] [Introduce durable River jobs and worker execution (#34)](https://github.com/codify-studios/swellfin/issues/34)
  - Versioned River migrations, shared Ent/SQL transactions, persistent workspace-scoped operation state and idempotent enqueueing.
  - Separate worker process, bounded concurrency and retries, execution tokens, cancellation, reconciliation, health checks and graceful shutdown.
  - Go integration tests for concurrent execution, duplicate delivery, rollback, cancellation, simulated crash recovery and worker restart. See [Durable Job Execution](docs/job-execution.md).
- [ ] [Implement secure deployment agent enrollment and protocol (#35)](https://github.com/codify-studios/swellfin/issues/35)
  - Outbound authenticated connectivity, single-use enrollment tokens, rotating machine credentials and revocation.
  - Typed provider operations instead of unrestricted remote shell execution.
- [ ] [Persist target health history and Docker/Podman capability probes (#36)](https://github.com/codify-studios/swellfin/issues/36)
  - Detect engine versions, Compose provider capabilities, platform architecture, storage, networking, registry access and runtime health.
  - Persist snapshots, meaningful changes and stale/unknown status.
  - Report incompatibilities before attempting a deployment.

**Outcome:** projects can define isolated environments, associate them with authorized deployment targets and understand target compatibility without exposing privileged runtime APIs.

### 4. Git & OCI Builds

**Priority:** P0

**Goal:** turn existing application source and configuration into immutable, portable OCI artifacts using isolated build infrastructure.

- [ ] [Add first Git provider integration (#10)](https://github.com/codify-studios/swellfin/issues/10)
  - Start with GitHub App integration and a provider-independent Git interface.
- [ ] [Add persistent workspace notifications and actionable change history (#37)](https://github.com/codify-studios/swellfin/issues/37)
- [ ] [Implement signed Git change detection and source revision history (#38)](https://github.com/codify-studios/swellfin/issues/38)
  - Deduplicate authenticated webhook deliveries.
  - Detect relevant repository and monorepo build-context changes.
  - Notify users about changes and offer an explicit Build now action.
- [ ] [Add OCI registries, artifact inventory and prebuilt image import (#39)](https://github.com/codify-studios/swellfin/issues/39)
  - Support existing OCI registries and evaluate optional self-hosted Zot.
  - Resolve image references to immutable digests and record platform compatibility.
- [ ] [Isolate standalone BuildKit workers and build execution (#40)](https://github.com/codify-studios/swellfin/issues/40)
- [ ] [Implement OCI build pipeline (#12)](https://github.com/codify-studios/swellfin/issues/12)
  - Support native Dockerfile and Containerfile builds.
  - Use standalone BuildKit without requiring Docker Engine, Podman or Docker Buildx in the central build path.
  - Persist build history, progress, cancellations, image digests and source revisions.
- [ ] [Support multi-service Compose source builds and artifact sets (#41)](https://github.com/codify-studios/swellfin/issues/41)
  - Build services centrally and resolve image-only services to immutable OCI digests.
  - Respect supported Compose build configuration, profiles and service topology.
  - Present clear validation errors for unsupported or incompatible features.
- [ ] [Add Railpack automatic source builds (#42)](https://github.com/codify-studios/swellfin/issues/42)
  - Use the generated Railpack plan and corresponding BuildKit frontend.
  - Preserve Dockerfile, Containerfile and Compose as independent, first-class source modes.
- [ ] [Add artifact SBOMs, provenance, image scanning and signing (#43)](https://github.com/codify-studios/swellfin/issues/43)
  - Evaluate SPDX or CycloneDX, in-toto/SLSA, Trivy and Sigstore Cosign.

#### Supported build inputs

| Input | Priority | Build strategy |
| --- | --- | --- |
| Dockerfile / Containerfile | P0 | Native standalone BuildKit frontend |
| Compose files | P0 | Central BuildKit builds and OCI resolution for individual services |
| Application source without a build definition | P0 | Railpack with BuildKit |
| Prebuilt OCI images | P0 | Registry import and digest resolution |
| Cloud Native Buildpacks | P1 | Additional CNB provider with Kubernetes integration; evaluate kpack |

All source modes follow the same digest-based OCI artifact contract. Users explicitly select their build mode; existing Dockerfiles and Compose files are not silently replaced by automatic detection.

**Outcome:** a connected Git repository or an externally built image can produce an immutable OCI artifact or multi-service artifact set that can be delivered to compatible deployment targets.

### 5. Deployments & Runtime

**Priority:** P0

**Goal:** safely deploy and operate immutable application revisions across supported runtimes.

- [ ] [Implement deployment lifecycle and rollback (#13)](https://github.com/codify-studios/swellfin/issues/13)
  - Implement single-image deployment adapters for Docker Engine and Podman.
  - Perform capability checks before deployment.
  - Persist desired and observed revisions, readiness and failure states.
  - Reconcile interrupted operations and support rollback to a previous compatible revision.
- [ ] [Deploy and roll back Compose workloads on Docker and Podman (#44)](https://github.com/codify-studios/swellfin/issues/44)
  - Deploy digest-pinned images without implicitly building on the target.
  - Preserve supported service dependencies, networks, volumes and health checks.
- [ ] [Add runtime workload management (#14)](https://github.com/codify-studios/swellfin/issues/14)
  - Inspect workloads and execute supported start, stop and restart operations.
  - Detect runtime drift and distinguish intended from observed state.
- [ ] [Implement optional Traefik routing and managed TLS (#45)](https://github.com/codify-studios/swellfin/issues/45)
  - Domain configuration, private services, certificate management and compatibility with existing routing.
- [ ] [Implement notification, automatic build and deployment approval policies (#46)](https://github.com/codify-studios/swellfin/issues/46)
  - Manual delivery and notification-first defaults.
  - Explicit opt-in automatic builds and deployments.
  - Environment-specific approvals and immutable artifact promotion.

**Outcome:** authorized users can deploy an artifact to an environment, observe its health, perform supported workload operations and roll back to a previous revision. Rollback does not automatically revert application data, persistent volumes or database migrations.

### 6. Observability & Release

**Priority:** P0

**Goal:** make the platform operationally useful and prepare its first public release.

- [ ] [Implement live metrics and centralized logs (#15)](https://github.com/codify-studios/swellfin/issues/15)
  - Instrument the control plane, workers and agents with OpenTelemetry.
  - Provide integrated logs, metrics, target health and deployment timelines.
  - Support external OTLP exports, Prometheus-compatible metrics and optional Loki integration.
  - Enforce workspace isolation, retention, redaction and bounded resource usage.
- [ ] [Implement workspace audit log viewer (#16)](https://github.com/codify-studios/swellfin/issues/16)
  - Authorized, paginated and filtered audit history with request correlation and configurable retention.
- [ ] [Polish frontend design system and release UX (#56)](https://github.com/codify-studios/swellfin/issues/56)
  - Standardize dropdowns, selectors, forms, dialogs, tables and interaction states using the existing UI system.
  - Verify responsive layouts, keyboard navigation, focus, contrast and light/dark/system themes after P0 functionality is implemented.
- [ ] [Prepare initial public release (#17)](https://github.com/codify-studios/swellfin/issues/17)
  - Verify the complete Docker and Podman delivery workflow, including Compose and all P0 source modes.
  - Publish versioned, signed OCI release artifacts.
  - Document installation, upgrades, supported platforms, known limitations and the security trust model.
  - Verify backup, restore, encryption key recovery and operational failure handling.
  - Complete remaining administrative and membership auditing (#3).
  - Complete the frontend design and usability review before publishing the initial release.

**Outcome:** users have access to application logs, supported metrics and authorized audit history; operators have versioned images, installation instructions and tested recovery procedures.

### 7. Kubernetes & GitOps

**Priority:** P1

**Goal:** extend the common delivery model to Kubernetes without requiring users to abandon their existing GitOps workflows.

- [ ] [Implement Kubernetes and K3s deployment targets (#47)](https://github.com/codify-studios/swellfin/issues/47)
  - Scoped cluster connectivity and RBAC, capability discovery and declarative native deployment mode.
  - Observe workload readiness and support existing Gateway API or Ingress infrastructure.
- [ ] [Add optional Flux GitOps delivery integration (#48)](https://github.com/codify-studios/swellfin/issues/48)
  - Connect existing Flux installations or offer guided, explicitly authorized bootstrap.
  - Promote immutable image digests through Git commits or pull requests.
  - Observe reconciliation, applied revisions and workload readiness.
  - Prevent conflicting ownership between direct API deployment and GitOps controllers.
- [ ] [Integrate Cloud Native Buildpacks with Kubernetes (#49)](https://github.com/codify-studios/swellfin/issues/49)
  - Evaluate kpack as a cluster-native build provider.
  - Preserve the same OCI artifact, provenance and delivery contracts.
  - Avoid duplicate automation triggers.

**Outcome:** Kubernetes users can choose native deployment or optional Flux-based delivery, while Cloud Native Buildpacks extend the available build strategies. Existing Dockerfile, Compose and Railpack source modes remain supported.

### 8. External Platform Integrations

**Priority:** P1

**Goal:** allow users to connect existing application delivery platforms through their native authenticated APIs.

- [ ] [Integrate Dokploy deployment targets (#50)](https://github.com/codify-studios/swellfin/issues/50)
- [ ] [Integrate Coolify deployment targets (#51)](https://github.com/codify-studios/swellfin/issues/51)
- [ ] [Add optional HashiCorp Vault Transit integration (#58)](https://github.com/codify-studios/swellfin/issues/58)

Each integration must verify credentials, supported API versions, artifact-based deployment, runtime status, logs and rollback capabilities. The platform must clearly report unsupported operations and avoid overriding provider-managed routing or workloads.

**Outcome:** existing deployments can be managed through supported provider integrations without requiring users to replace their infrastructure.

### 9. Advanced Runtime Integrations

**Priority:** P2

**Goal:** expand runtime and execution options after the core platform is stable.

- [ ] [Evaluate and integrate CapRover deployment targets (#52)](https://github.com/codify-studios/swellfin/issues/52)
- [ ] [Evaluate and integrate Nomad deployment targets (#53)](https://github.com/codify-studios/swellfin/issues/53)
- [ ] [Evaluate stronger multi-tenant build and execution isolation (#54)](https://github.com/codify-studios/swellfin/issues/54)
  - Dedicated workers and stronger sandbox or VM boundaries.
  - Workspace-level quotas and verified cache, filesystem and network isolation.

Review provider licensing, API capabilities, operational requirements and security properties before implementation. Optional external platforms must not become mandatory dependencies of the open-source core.

**Outcome:** additional runtimes and stronger execution boundaries can be introduced through the same provider and artifact contracts.

## Initial release scope

The initial release is intended to support the following workflow:

1. Sign in and select a workspace.
2. Create a project and configure an environment.
3. Connect a Git repository, select a Dockerfile, Containerfile, Compose file or Railpack build, or import a prebuilt OCI image.
4. Configure protected secrets, connect a Docker or Podman target and verify its capabilities.
5. Build or resolve immutable OCI artifacts and review the deployment plan.
6. Deploy a single application or a supported multi-service Compose workload.
7. Observe runtime health, logs, metrics, deployment history and relevant changes in realtime.
8. Promote the same compatible artifact to another environment or roll back to a previous revision.
9. Configure optional automatic builds, deployment policies and approvals.

## Engineering principles

- Prefer established open-source components and narrowly scoped provider interfaces.
- Keep source builds independent from the deployment runtime. Build centrally, deliver immutable OCI digests and promote artifacts only to compatible targets.
- Support existing Dockerfiles, Containerfiles and Compose configurations as first-class inputs.
- Keep authorization, workspace isolation and resource ownership enforced by the backend.
- Store recoverable credentials with versioned authenticated encryption and support key rotation. Hash verification-only tokens and never expose secrets in operational or audit data.
- Prefer secure agent enrollment and authenticated outbound connectivity over public privileged runtime sockets.
- Keep cryptographic agility and post-quantum migration in scope without claiming universal quantum-proof security.
- Persist durable jobs in PostgreSQL through River. Enqueue atomically with associated state changes or use a tested transactional outbox.
- Design for retries, cancellation, reconciliation and idempotency rather than assuming exactly-once execution.
- Record security-sensitive changes in a centralized audit trail. Commit state changes and required audit records atomically.
- Notify realtime subscribers only after successful commits. Treat RPC responses and database state as authoritative.
- Persist meaningful Git and target changes and make user actions explicitly authorized. Automation is opt-in and policy-driven.
- Isolate build execution, caches, secrets and resources. Do not equate rootless execution with complete hostile multi-tenant isolation.
- Write all automated unit and integration tests in Go. Run formatting, linting and production builds for the web application in CI.
- Keep database changes reproducible through versioned Ent and Atlas migrations.
- Verify provider compatibility, dependencies and security properties before advertising support.
- Avoid committing delivery dates, release versions or production-readiness claims until their prerequisites and release gates are satisfied.

## Tracking progress

Use the [GitHub milestones](https://github.com/codify-studios/swellfin/milestones) to track completion and [GitHub issues](https://github.com/codify-studios/swellfin/issues) for detailed acceptance criteria. Update this document as milestones evolve. Contributions, feedback and proposals are welcome through the repository.

---

<p align="center">
  Made with ❤️ by <a href="https://github.com/codify-studios">codifyStudios</a>
</p>
