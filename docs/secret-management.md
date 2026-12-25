# Secret Management

## Status and boundaries

swellfin supports encrypted, versioned secret storage at workspace, project
and environment scope. The local keyring and OpenBao Transit are supported
wrapping-key providers. Application users manage secrets through metadata-only
RPCs and a write-only web interface. Infrastructure operators manage wrapping
keys through the administration CLI or their external key-management system.

Builds, deployments, registry/Git credential consumers and deployment agents
are not implemented yet. Saving a secret does not inject it into a workload,
connect a target or authorize a future consumer. HashiCorp Vault integration
is planned separately; it is not an implemented or tested provider.

See [Architecture](architecture.md), [Audit Logging](audit-logging.md) and
[Realtime Architecture](realtime.md).

## Scope and permissions

| Scope | Ownership and addressing |
| --- | --- |
| Workspace | Workspace ID; neither project nor environment ID |
| Project | Workspace and project IDs; no environment ID |
| Environment | Workspace, parent project and environment IDs |

The backend verifies authenticated membership and the complete parent
hierarchy. A secret belongs to exactly one scope and cannot be moved or
renamed. Listing and retrieving operate on the exact requested scope;
workspace and project secrets are not implicitly inherited by environments.
Names may be reused in distinct scopes. Future consumers must explicitly
select permitted secret references and define resolution and precedence.

| Operation | Owner | Admin | Member | Viewer |
| --- | --- | --- | --- | --- |
| List/read metadata and version history | Yes | Yes | No | No |
| Create, replace value, disable or enable | Yes | Yes | No | No |
| Permanently delete a disabled secret | Yes | No | No | No |
| Reveal stored plaintext through application RPC | No | No | No | No |

Project and environment secrets are readable as metadata while their parents
are archived, but application mutations are blocked until the relevant
parents are restored. Workspace secrets are unaffected by project archival.
Database maintenance rewrapping is an infrastructure operation, not a
workspace role privilege. It may process archived and disabled records.

## Data model and lifecycle

PostgreSQL stores secret metadata separately from immutable value versions.
Metadata includes the secret UUID, workspace scope, optional direct project
or environment association, name, timestamps and optional disabled timestamp.
A version has its own UUID and positive sequential number, creation time,
encrypted value, envelope format and algorithm, wrapping provider identity,
wrapping key version and wrapped data key. Rewrapping may change wrapping
metadata and its rewrap timestamp without changing the value ciphertext.

Names must match `^[A-Z_][A-Z0-9_]{0,127}$`. They are case-sensitive and
never normalized. Values may be empty (explicitly provided), binary or
multiline, up to 64 KiB of original bytes. Whitespace is preserved. Names
are unique within their exact scope, including disabled secrets.

- Creation creates value version 1.
- Each successful value replacement creates a new encrypted version,
  including when the provided value happens to be identical. Older versions
  remain encrypted and their metadata remains available to authorized users.
- Disabling and re-enabling do not delete data or create value versions.
  Repeating an unchanged state is a no-op. Value rotation while disabled
  preserves the disabled state.
- Permanent deletion requires the workspace owner, a disabled secret, active
  scope parents, and its exact name as confirmation. It explicitly removes
  every stored version and the metadata record in the same transaction.
  Historical audit events are retained. The name becomes reusable only on
  successful commit and a subsequent create receives a different UUID.

There is no application operation to reveal or restore a historical plaintext
value, delete individual versions, move secrets between scopes or rename them.
Disabling or deleting a record does not revoke a credential in an external
system or remove retained offline backups.

The project and environment foreign keys use restrictive deletion semantics.
Neither parent may be deleted while directly associated secrets remain,
including disabled secrets. Restore archived parents and explicitly remove
their secrets before deleting the parents. These constraints do not delete
workspace-level secrets when a project is deleted.

## Encryption architecture

Each value version receives a fresh randomly generated 256-bit data encryption
key (DEK). AES-256-GCM encrypts the value using a fresh random nonce and
authenticated additional data binding it to the immutable workspace, scope
resource, secret and version identifiers. Workspace and environment bindings
retain their original version-1 encoding; direct project scope has a
domain-separated encoding.

The wrapping provider protects the DEK independently of the value. PostgreSQL
stores the authenticated ciphertext and the wrapped DEK, not the cleartext
value, DEK or master wrapping key. The local provider derives a context-bound
wrapping key from the selected master key using HKDF-SHA-256 and authenticates
wrapping metadata. OpenBao uses a derived AES-256-GCM Transit key. Provider
identity, format, algorithm and key version are explicit; the service does
not silently substitute another provider or key.

Copying an envelope to a different resource, scope or version does not
produce a valid decryption. Unknown formats, malformed ciphertext and
unavailable key providers are rejected. The backend attempts to clear
temporary sensitive byte buffers, but Go, browser memory and operating-system
caches do not provide a guarantee of complete memory erasure.

This protects stored values against an unauthorized database-only read, not
against compromise of the running server, its key material, external
provider credentials or a privileged operator. It does not assert FIPS
certification or universal post-quantum security. TLS protection is a separate
transport requirement.

## Local development and local keyring

The server requires a valid active provider when it starts. The local
provider is the default and needs a keyring file outside the repository and
database. Initialize it once as the operating-system identity that owns
the development process:

```bash
mkdir -p "$HOME/.config/swellfin/keys"
chmod 700 "$HOME/.config/swellfin/keys"

go run ./cmd/cli secrets keyring init \
  --file "$HOME/.config/swellfin/keys/keyring.json" \
  --key-id swellfin-local
```

Set the following in the local, ignored `.env` file, replacing the example
path with the absolute path on your machine:

```dotenv
SWELLFIN_SECRETS_PROVIDER=local
SWELLFIN_SECRETS_KEYRING_FILE=/home/you/.config/swellfin/keys/keyring.json
```

Keep the keyring file readable only by its intended process identity (0600)
and the parent directory protected (0700 is recommended). Do not commit the
file, print its contents, put it into a container image, or store it with
an unprotected database backup. Initializing a new keyring cannot recover
data encrypted under a lost keyring. Initialization does not overwrite an
existing file.

For replicated backend instances, provision the same effective keyring and
key identity to each instance through secure infrastructure management. Do
not generate independent keyrings per replica for the same database.

Restart the backend after changing provider configuration. Use verified
HTTPS for browser/remote access; plain HTTP is for local development only.

## Optional OpenBao Transit

An operator may configure an existing OpenBao instance instead of a local
master key. Secret ciphertext remains in PostgreSQL; OpenBao wraps,
unwraps and rewraps DEKs. The application does not use a KV engine to store
secret values or manage the external master key lifecycle.

Provision a dedicated Transit mount and existing key with:

- Type `aes256-gcm96`.
- Key derivation enabled.
- Convergent encryption disabled.
- Exportability and plaintext backup disabled.

The configured address must be HTTPS; the provider verifies server
certificates and requires TLS 1.3. Provide a trusted CA file where needed.
The stable, operator-chosen instance ID, namespace, mount and key name form
the wrapping provider's key identity. Preserve that identity across routine
endpoint changes; do not reuse it for unrelated key material.

Example configuration (replace all example paths and identities):

```dotenv
SWELLFIN_SECRETS_PROVIDER=openbao
SWELLFIN_SECRETS_OPENBAO_ADDR=https://openbao.example.com:8200
SWELLFIN_SECRETS_OPENBAO_INSTANCE_ID=production-openbao
SWELLFIN_SECRETS_OPENBAO_MOUNT=transit
SWELLFIN_SECRETS_OPENBAO_KEY=swellfin
SWELLFIN_SECRETS_OPENBAO_NAMESPACE=
SWELLFIN_SECRETS_OPENBAO_TOKEN_FILE=/absolute/path/to/openbao-token
SWELLFIN_SECRETS_OPENBAO_CA_FILE=/absolute/path/to/openbao-ca.pem
```

The mount and key default to `transit` and `swellfin`. Namespace is
optional. A CA file is optional when system trust is sufficient.
Keep the token in a private regular file (0600). The provider reads it for
each request; the operator must provision and renew or replace credentials
before expiry. Token issuance and renewal are not managed by swellfin.

Example narrowly scoped Transit ACL for the default mount and key:

```hcl
path "transit/keys/swellfin" {
  capabilities = ["read"]
}

path "transit/encrypt/swellfin" {
  capabilities = ["update"]
}

path "transit/decrypt/swellfin" {
  capabilities = ["update"]
}

path "transit/rewrap/swellfin" {
  capabilities = ["update"]
}
```

Use a dedicated non-root token. Do not grant the service key creation,
rotation, export, backup, deletion or unrestricted administrative access.
The operator is responsible for external key rotation, availability,
backup, recovery, monitoring and token replacement. Provider errors returned
by application operations are sanitized; diagnose availability and ACL
problems through authorized infrastructure tooling without logging secrets.

See the [OpenBao Transit API](https://openbao.org/docs/api/secret/transit/)
and [OpenBao documentation](https://openbao.org/docs/) for operator procedures.
The development-mode OpenBao instance in the test script is disposable and
must never be used for production secrets.

## Value rotation versus wrapping-key rotation

**Value rotation** replaces the actual credential and creates a new encrypted
value version. A credential must also be rotated or revoked at its issuing
system when required. Previous versions and backups remain until separately
removed or expired.

**Wrapping-key rotation** changes which key protects the existing DEK. It
does not change the secret value, its version number or value ciphertext and
does not revoke an external credential. The maintenance CLI rewraps existing
versions and preserves the resource metadata and historical audit records.

### Local wrapping-key rotation

Use the CLI from the repository root, with the appropriate database and
provider configuration available in the process environment. The command
examples assume the first key version is 1 and the next is 2. Verify the
actual staged version reported by the CLI.

1. Back up the database and current keyring securely. Quiesce secret writes
   and coordinate all server/worker instances before switching the active key.
2. Stage a new key into a **new file**, retaining the old active version:

```bash
keys="$HOME/.config/swellfin/keys"

go run ./cmd/cli secrets keyring stage \
  --source "$keys/keyring.json" \
  --output "$keys/keyring-staged.json"
```

3. Activate the staged version into another new file:

```bash
go run ./cmd/cli secrets keyring activate \
  --source "$keys/keyring-staged.json" \
  --output "$keys/keyring-v2.json" \
  --version 2
```

4. Configure every backend and maintenance process to use the activated
   keyring, then restart them in coordination. The activated file retains
   historical keys so existing versions can be read. Stale instances with
   the old file must not continue writing or be expected to read newly
   encrypted versions.
5. Inventory and rewrap records as described below, verify recovery and
   resume routine operations according to the maintenance window.

Do not edit or remove keyring entries manually. Staging and activation refuse
overwrites, and activation only accepts an existing newer version.

### Inventory and bounded rewrapping

The read-only status command counts database references to provider/key
identity/version combinations. It does not initialize a key provider and
does not output plaintext or ciphertext:

```bash
go run ./cmd/cli secrets keyring status
```

An optional `--workspace <workspace-uuid>` restricts the inventory.
These counts cover the current database, not offline backups or independent
deployments.

Select the exact old provider, key ID and version. Specify either
`--all-workspaces` or `--workspace <workspace-uuid>` explicitly. The
following command is a dry run:

```bash
go run ./cmd/cli secrets rewrap \
  --from-provider local \
  --from-key-id swellfin-local \
  --from-version 1 \
  --all-workspaces
```

After reviewing the count, apply a bounded batch:

```bash
go run ./cmd/cli secrets rewrap \
  --from-provider local \
  --from-key-id swellfin-local \
  --from-version 1 \
  --all-workspaces \
  --limit 100 \
  --apply
```

The default batch size is 100; the maximum is 1000. Use the optional
`--timeout` flag to bound execution. Rewrap uses the configured active
provider and, if necessary, the historical reader. Each changed version and
its system audit event commit atomically. A partially completed batch can
be retried; already migrated versions are not selected again. Repeat until
the selected source reference count is zero. Investigate errors or lack of
progress before removing any historical access.

For OpenBao rotation, the operator first rotates the existing Transit key
outside swellfin. Keep the old key versions decryptable during rewrap and
use the exact provider/key identity and old version from `keyring status`.
Do not raise minimum decryption versions or remove historical keys until
current data and any retained backups have a tested recovery path.

### Provider or key-identity migration

A single optional historical reader can be configured explicitly using the
`SWELLFIN_SECRETS_READER_*` environment settings. Use a distinct provider
reference from the active provider; the matching historical reference must
remain available. The reader accepts local or OpenBao configuration as
shown in [the environment example](../.env.example). This is not a fallback
for unknown or unavailable keys.

With writes quiesced, configure the destination as active and the source as
reader, coordinate all replicas, and use the exact source reference and
version in the rewrap CLI. Run batches for every remaining historical version.
Verify that status shows no source references and test decryption or recovery
in an isolated environment before removing the reader configuration. Retain
recoverable historical key material for as long as old backups need it.
Cross-provider migration unwraps and rewraps DEKs; the encrypted secret
values remain unchanged.

## Backup, recovery and incident handling

- Back up PostgreSQL, including encrypted secret/version records and audit
  history, and back up the corresponding key material independently with
  access controls and encryption appropriate to sensitive credentials.
- For local keys, retain the exact key identity and all key versions needed
  by retained snapshots. For OpenBao, use the operator's tested encrypted
  storage backup and recovery process, including required seal/unseal or
  recovery infrastructure. Non-exportable Transit keys are not recoverable
  by exporting the key through the application.
- Record provider identity, configuration paths and key-version inventory
  without recording token or key values in operational tickets. Protect
  credentials and recovery material separately from ordinary application
  backups.
- Practice restores against isolated databases and provider instances. Verify
  the required historical versions are accessible before declaring recovery
  successful or retiring keys.
- If key material is lost, the corresponding ciphertext cannot be recovered
  without the matching historical wrapping key. Restoring a database alone
  or creating a new key with the same name does not recover the values.
- If compromise is suspected, restrict access, revoke compromised provider
  tokens, preserve audit evidence, identify affected records and rotate the
  actual external credentials. Replace compromised wrapping keys and migrate
  recoverable encrypted versions. Rewrapping alone cannot undo earlier
  disclosure or protect already-copied backups encrypted under a compromised
  key.
- Deletion from the live database is not guaranteed secure erasure from
  backups, replicas, storage media or memory. Align backup retention and
  incident response with the deployment's security requirements.

Key destruction, automatic historical-key retirement, automated backup
or rotation scheduling and a dedicated disaster-recovery workflow are not
implemented by this feature.

## Application RPC and web interface

All operations require authenticated, authorized access to the exact scope.

| Method | Result |
| --- | --- |
| `secret.list` | `{ "secrets": [...] }`, metadata only |
| `secret.get` | Secret metadata |
| `secret.versions` | `{ "versions": [...] }`, ID, version number and creation time only |
| `secret.create` | Created secret metadata |
| `secret.updateValue` | Updated secret metadata |
| `secret.disable` | Secret metadata |
| `secret.enable` | Secret metadata |
| `secret.delete` | Deleted workspace and secret identifiers |

Use `workspaceId` for workspace scope, add `projectId` for project
scope, and add both `projectId` and `environmentId` for environment scope.
Lookups and existing-secret mutations also require `secretId`.
Create requires `name` and canonical padded standard Base64
`valueBase64`; value replacement requires `valueBase64`.
Deletion requires `confirmationName`. Base64 is transport encoding,
not encryption. Omitted/null value fields are rejected; an explicitly
empty Base64 string represents zero bytes.

For example, this is a **disposable test value**, never a real credential:

```json
{
  "workspaceId": "<workspace-uuid>",
  "name": "TEST_TOKEN",
  "valueBase64": "dGVzdA=="
}
```

No response contains a secret value, ciphertext, wrapped key or keyring.
The web application provides workspace secrets and scoped management within
project and environment views to owners and administrators. It offers
creation, value replacement, metadata-only version history, lifecycle actions
and owner-only confirmed deletion. Secret values are write-only, kept out of
query-cache metadata and cleared from the input after submission, subject
to browser and runtime memory limitations.

Ordinary RPC payloads remain limited to 8 KiB; secret value writes allow up
to 96 KiB of encoded request data, and the WebSocket message limit is 128 KiB.
The decoded secret limit is 64 KiB.

## Audit, notifications and redaction

Creation, value replacement, disable, enable and permanent deletion write
the required audit event in the same database transaction. Successful key
rewrapping records `secret.key.rewrapped` for the version with a system
actor when executed through the maintenance CLI. No-op lifecycle changes,
rejected requests and failed transactions create no successful mutation event.

Only after commit, a user-facing secret mutation publishes a generic
`{"type":"secret.changed"}` invalidation on the privileged channel
`workspace-secrets:<workspace-id>`. This channel requires an owner or
administrator and is distinct from ordinary workspace channels. It carries
no secret name, identifier, scope, value or version. Maintenance rewrapping
does not publish a user-facing value-change event. Publication failure does
not roll back committed data.

The client reloads authorized metadata after notification and reconnects.
Subscription authorization is periodically revalidated; role revocation
rejects subsequent protected RPCs immediately but existing subscription
revocation is not instantaneous. No secret values may enter operational logs,
audit records, realtime events, RPC replies or error details. Future jobs,
agents, Git, registry, build and telemetry integrations must carry only
authorized references and independently enforce redaction and least privilege.
Hash verification-only opaque agent tokens rather than storing recoverable
plaintext when those consumers are implemented.

## Verification

Go tests cover envelope encryption, context and tamper isolation, keyring
validation and rotation, simulated OpenBao TLS behavior and rewrapping,
versioning, exact scope and role checks, deletion dependencies, transaction
rollback, concurrent mutations, metadata-only RPC, redaction and distributed
privileged subscription behavior.

Run the backend tests with dedicated PostgreSQL and Valkey test URLs as
described in [Local Development](development.md):

```bash
go test -count=1 -v \
  ./internal/platform/security/encryption \
  ./internal/platform/security/keyproviders \
  ./internal/modules/secrets \
  ./internal/modules/audit \
  ./internal/transport/cli

go test -count=1 -v ./internal/transport/rpc \
  -run '^(TestSecretRPC|TestDistributedSecretEvents)'
```

Run the isolated, real OpenBao TLS integration test:

```bash
bash scripts/test-openbao.sh
```

The script uses Docker or Podman, OpenSSL, curl and Go, a pinned OpenBao
container, a temporary localhost port, a generated test CA and a short-lived
restricted token. It checks TLS and Transit access and executes the live Go
round trip, rewrap and foreign-context rejection test. It cleans up the
disposable instance and credentials on exit. Simulated tests additionally
exercise rotation between key versions and provider migration. Real external
key rotation and production OpenBao HA, authentication and recovery require
separate operational validation.

The live test is skipped by ordinary Go test runs unless the dedicated
`SWELLFIN_TEST_OPENBAO_*` variables are configured. The dedicated script fails
if the live test does not execute successfully. It is intended as a separate
backend CI step.

Frontend formatting, lint and production build checks and manual tests cover
the web flow. This implementation is an encrypted storage foundation, not
a claim of production readiness or end-to-end secure secret delivery to
unimplemented runtime consumers.
