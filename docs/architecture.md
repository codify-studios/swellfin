# swellfin — Architecture and engineering decisions

<!-- swellfin-architecture-plan:v1 -->

Status: accepted design direction, 2026-12-23. This is a target architecture,
not a claim that deployment, build or agent functionality is implemented.
GitHub issues define implementation scope and verification gates.

## 1. Goals and first release

swellfin is a self-hostable, open-source application delivery control plane.
It should simplify existing workflows, not require users to abandon their
Dockerfiles, Containerfiles, Compose files or external CI.

The P0 release supports Docker Engine and Podman, including their supported
Compose providers. Every source mode below is in P0: Dockerfile/Containerfile,
Compose, Railpack and imported OCI images. Kubernetes/K3s, optional Flux and
Cloud Native Buildpacks follow in P1. Dokploy and Coolify are additional P1
provider integrations. CapRover and Nomad are P2 candidates; verify provider
features and licensing before implementation.

No delivery date, universal feature parity, zero-downtime guarantee or
untrusted multi-tenant production guarantee follows from this design.

## 2. Component boundaries

```mermaid
flowchart TD
  UI[React web application] --> CP["Go control plane / HTTP + Centrifuge RPC"]
  CP --> DB[("PostgreSQL: state, audit, River jobs")]
  CP --> VK[("Valkey: sessions, realtime broker")]
  DB --> W[Go worker]
  W --> G[Git provider]
  W --> BK[Isolated standalone BuildKit workers]
  BK --> R[OCI registry]
  W --> A[Authenticated agent / provider adapters]
  A --> D[Docker / Compose]
  A --> P[Podman / Compose]
  A -.-> K[Kubernetes / Flux]
  A -.-> X[External platforms]
  D --> R
  P --> R
  K -.-> R
  CP --> O[Telemetry and audit UI / external exports]
  W --> O
  A --> O
```

The agent establishes an outbound authenticated connection to the control
plane; the deployment arrow represents authorized commands delivered over
that connection. The control plane coordinates operations, not arbitrary
remote shell sessions. Runtime adapters necessarily speak runtime-specific
APIs; the source build infrastructure must remain independent of Docker
Engine and Podman.

## 3. Resource model and authorization

Workspaces own deployment target records and scoped secret records. Projects own environments. Secrets have an immutable workspace, direct project or environment scope; each value version has an independent encrypted envelope.
An environment has an optional, explicit target binding. Each build resolves an
immutable source revision and produces an artifact or a multi-service
artifact set. Each deployment revision pins artifact digests, environment,
target and configuration/secret versions.

These names describe logical boundaries, not frozen database schemas.
Existing project/environment archival rules remain authoritative. The implemented target model uses stable UUIDs, immutable workspace ownership and provider kind, workspace-scoped reserved slugs, and an archival timestamp. Environment bindings are nullable and validated against workspace ownership and active lifecycle state. A target referenced by any active or archived environment cannot be archived. See [Deployment Targets](deployment-targets.md) for the current model and RPC contract.
Projects and environments with directly associated secrets cannot be permanently deleted, including when those secrets are disabled. The backend enforces scope ownership and restrictive database dependencies. Deletion of resources with future dependent bindings, artifacts or revisions must be explicitly designed and protected; never cascade into data loss.

The backend authenticates and authorizes every operation. Target administration requires owner/admin permissions; members and viewers have read access within their workspace. Secret metadata reads and mutations require owner/admin roles; permanent secret deletion requires owner, a disabled secret and exact name confirmation. Stored plaintext values are not exposed through application RPC. Future credential consumers and destructive operations require separate least-privilege policy. Do not trust client-supplied actor identity.
Create new audit events in the same SQL transaction as required mutations.
Publish small authoritatively scoped realtime invalidations after commit.

## 4. Connectivity and capability checks

The current target foundation registers Docker Engine and Podman metadata only. Encrypted secret storage (#11) is implemented, but the following connectivity and capability design remains planned (#35 and #36); a target registration is not evidence that a host is connected, healthy or able to deploy.

Agent-first connectivity for managed hosts: an outbound TLS connection,
one-time enrollment token, rotating scoped machine credentials, authenticated
versioned commands and explicit revocation. Keep the agent separate from
browser WebSocket RPC. Do not expose an unauthenticated or public Docker or
Podman socket. Runtime socket access is highly privileged. Rootless support,
host isolation and command permissions must be tested, not assumed.
Direct provider APIs are appropriate for platforms that already expose
authenticated operations; optional SSH connectivity is not an MVP dependency.

Read-only target probes compare engine/Compose versions, platform architecture,
CPU/memory/disk, rootless mode, networking, volumes, registry/TLS/routing
prerequisites and supported operations. Persist meaningful capability
snapshots, timestamps, health history and change events in PostgreSQL.
Separate connectivity from runtime health and capabilities; stale and
unknown data are explicit. Schedule periodic and manual checks. Intrusive
test deployment requires separate opt-in. Show the user why a deployment
cannot proceed before applying anything.

## 5. Source modes, builder and OCI artifacts

| Source mode | Priority | Execution |
| --- | --- | --- |
| Dockerfile / Containerfile | P0 | Native standalone BuildKit Dockerfile frontend |
| Compose | P0 | Parse supported Compose semantics; build services centrally with BuildKit and resolve image-only services |
| Railpack | P0 | Generate plan and execute the matching BuildKit frontend directly |
| Prebuilt OCI image | P0 | Resolve registry reference to digest; no source build required |
| Cloud Native Buildpacks | P1 | Alternative CNB provider with Kubernetes; evaluate kpack |

Detect existing files and offer an explicit user-selectable mode. If Compose
and a Dockerfile are both present, offer Compose as the natural multi-service
option without silently choosing it. Preserve explicitly selected context,
Dockerfile, stage, platforms, profiles and supported build parameters.

BuildKit can run independently of Docker Engine. Railpack is an automatic
build-plan frontend, not a replacement for existing build definitions.
Use Railpack's plan preparation and matching frontend rather than a Docker
load workflow. Compose describes multi-service topology; it is not itself
an OCI image builder. Define a supported Compose subset and clearly reject
unsupported or ambiguous fields, including privileged host-access and
build/pull policy combinations requiring explicit handling.

Build each selected service as required, capture the immutable OCI digest
and platform, and persist the versioned service-set manifest. Image-only
services do not need builds. Preserve applicable network, volume, health
and dependency configuration. No implicit rebuild on deployment hosts.
Do not promise lossless Compose conversion to Kubernetes.

Use OCI Image, Distribution and Runtime standards as the portability
contract. An artifact includes a content-addressed image manifest or image
index; a multi-service revision is a separate versioned application record.
Build once and promote the same digest only where platform and capability
requirements are compatible. Multi-architecture output requires supported
worker architectures or explicitly validated emulation.

Support external registries first, with optional self-hosted Zot.
Evaluate SPDX/CycloneDX SBOMs, in-toto/SLSA provenance, Trivy scanning and
Sigstore Cosign signatures. Supply-chain policy must also cover imported
images. A digest is not a security review or a guarantee of reproducibility.

## 6. Durable jobs and deployment reconciliation

The durable job foundation uses River OSS with PostgreSQL and a separately runnable Go worker (`cmd/worker`). Operation state and River job insertion share a single SQL transaction through the database transaction adapter. River migrations are versioned separately from Atlas application migrations.
Keep business state in relational tables, not solely queue entries.
Use one actual transaction for durable mutation plus enqueue, or a tested
transactional outbox where the Ent and queue transaction APIs differ.
Never assume two separate committed writes are atomic.

The initial internal `noop` operation verifies execution, bounded retries, cancellation, duplicate delivery protection, execution tokens and reconciliation. Build, deploy, verify, rollback and target check are planned durable operation types.
Jobs must tolerate retries and uncertain remote responses using stable
operation IDs, idempotency, bounded timeouts and reconciliation.
Serialize incompatible resource operations and make cancellation explicit.
Do not promise exactly-once execution. Valkey remains the session and
realtime broker, not the durable queue.

Workers provide separate liveness and readiness endpoints, bounded concurrency and graceful shutdown. Interrupted jobs can resume without consuming their retry budget. See [Durable Job Execution](job-execution.md) for implementation details and current limitations.

Deployment lifecycle: request -> queue -> apply -> verify -> ready or
failed/canceled. Store desired and observed revisions separately, including
health and runtime identities. Rollback chooses a previous verified
compatible revision. It does not roll back persistent application data
or schema migrations. Zero downtime depends on workload/provider features.

## 7. Git revisions, notifications and automation

Start with GitHub App integration and a narrow provider interface for later
Git services. Pin builds to a commit SHA and selected context. Authenticate
webhooks, deduplicate deliveries, retain source revision history and compare
relevant build inputs, including monorepo paths.

Persist notifications for meaningful changes; realtime only signals that
state should be reloaded. Provide a notification center with View changes,
Build now, inspect target and appropriate deploy actions. Authorize actions
when executed, not just when the notification was delivered.

Manual/notify is the initial policy. Support explicit opt-in automatic build
and delivery, with environment-specific approvals and immutable artifact
promotion. Prevent duplicate builds and deployments across Git events,
provider automation and GitOps controllers. Never embed secret values in
change history.

## 8. Security and cryptographic agility

Recoverable secret storage is implemented (#11). Each value version uses
AES-256-GCM envelope encryption with a fresh data key, unique nonce and
authenticated immutable scope/resource/version context. Master wrapping keys
remain outside PostgreSQL. The local keyring and optional OpenBao Transit
are implemented providers. Key references and formats are versioned; the
maintenance CLI supports keyring staging/activation, reference inventory,
bounded transactional rewrapping and explicit provider migration. The
OpenBao integration requires verified TLS 1.3 and a restricted application
token. See [Secret Management](secret-management.md) for the actual access
contract, provider configuration, rotation, backup and recovery procedures.

Stored plaintext is write-only through application RPC. Secret notifications
use an owner/admin-only workspace channel and contain only an invalidation
type. Future jobs, agents, Git, registry and runtime consumers must resolve
authorized references and independently enforce least privilege and
redaction. Hash verification-only opaque tokens instead of retaining their
cleartext when agent enrollment is introduced. Use scoped short-lived
provider and agent identities where possible. Optional HashiCorp Vault
compatibility is planned separately and is not currently supported.

TLS 1.3 with supported hybrid X25519 + ML-KEM key exchange is the preferred
post-quantum migration direction. Verify negotiation and termination
boundaries, especially proxies and other external services. Support algorithm
and key versioning. ML-KEM is key encapsulation, not bulk data encryption;
post-quantum authentication/signature support may be evaluated separately.
Do not claim full end-to-end quantum safety or FIPS certification.

Build workers are separate execution boundaries. Isolate workspaces, cache,
secret mounts, disk, network access and resources. Pin trusted frontends,
deny dangerous entitlements by default and redact credentials. Untrusted
Dockerfiles and build scripts are executable code. First support trusted
operators and owned workloads; hostile multi-tenant execution requires
stronger validated isolation. Target endpoints also require an explicit
network access policy, including DNS/rebinding, metadata-service and SSRF
considerations; allow needed private hosts intentionally, not by opening
unrestricted network access.

## 9. Kubernetes and external providers

Kubernetes/K3s adds scoped API deployment and optional Flux GitOps.
Users may connect an existing Flux installation or explicitly authorize
guided bootstrap. Separate source/build and GitOps configuration:
publish immutable image, update desired digest through a Git commit or PR,
then observe Flux reconciliation and workload readiness. Choose exactly
one owner of managed resources. Bootstrap privileges must not become
permanent deployment credentials.

Introduce Cloud Native Buildpacks alongside this integration and evaluate
kpack. The CNB output uses the same artifact contract. Do not remove any
P0 source mode. Optional Dokploy and Coolify integrations use authenticated
provider APIs and explicit advertised capabilities. Later, evaluate
CapRover and Nomad similarly. Verify licensing before making a component
mandatory in the OSS core; external optional targets may have other licenses.

## 10. Networking and operations

Use optional Traefik for unmanaged hosts with a constrained agent-managed
configuration provider, private services by default, domain and TLS
validation, protected ACME state and explicit conflict handling.
Accept existing proxies; do not compete with provider-managed routing.
For Kubernetes use suitable existing Gateway API/Ingress infrastructure.
Document supported HA and certificate management boundaries.

Use OpenTelemetry for instrumenting services and exporting telemetry,
Prometheus-compatible metrics and optional Loki log export.
Provide integrated logs, metrics, target health and deployment timelines
with protected historical access and realtime updates. Keep the external
export optional and enforce workspace scope, retention, cardinality limits,
redaction and backpressure. Audit events remain separate from telemetry.

## 11. Implementation and release gates

1. Provider-independent target metadata and environment binding (#9, implemented).
2. Encrypted secret storage (#11) and the durable River job foundation (#34) are implemented; enrollment protocol, credential consumers and read-only probes remain planned.
3. Git provider (#10), persisted changes/notifications, OCI registry and isolated workers.
4. BuildKit Dockerfile/Containerfile (#12), Compose build, Railpack, import and supply-chain evidence.
5. Docker/Podman revisions (#13), Compose deployment, runtime management (#14), Traefik and policy automation.
6. Observability (#15), audit UI (#16), final frontend design and usability polish, release verification (#17).
7. Kubernetes, Flux, CNB, external providers and stronger isolation as later milestones.

Complete remaining membership/administration audit work (#3) before public
release. Every schema change uses Ent/Atlas versioned migrations. All
automated application tests are in Go; frontend quality uses existing
format/lint/build checks. Validate real providers under integration tests
with isolated resources. Release requirements include backup/restore,
upgrade and key rotation, operational failure testing, supply-chain checks,
documented limitations and reproducible installation.

## Upstream references

- [BuildKit](https://github.com/moby/buildkit)
- [Compose Specification](https://github.com/compose-spec/compose-spec)
- [Compose build reference](https://docs.docker.com/reference/compose-file/build/)
- [Railpack production frontend](https://railpack.com/guides/running-railpack-in-production/)
- [Open Container Initiative](https://opencontainers.org/)
- [Cloud Native Buildpacks](https://buildpacks.io/) and [kpack](https://github.com/buildpacks-community/kpack)
- [Flux](https://fluxcd.io/)
- [River](https://riverqueue.com/)
- [Zot](https://zotregistry.dev/)
- [OpenBao](https://openbao.org/)
- [Traefik](https://doc.traefik.io/traefik/)
- [OpenTelemetry](https://opentelemetry.io/), [Prometheus](https://prometheus.io/) and [Loki](https://grafana.com/oss/loki/)
- [Sigstore](https://www.sigstore.dev/) and [Trivy](https://trivy.dev/)
- [NIST PQC standards](https://csrc.nist.gov/projects/post-quantum-cryptography)

Component versions, exact feature compatibility, licensing and security
properties must be verified at implementation time.
