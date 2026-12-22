# Local Development

This guide describes how to develop swellfin locally and run the same categories of checks as the GitHub Actions workflow. swellfin is in early development; this is not a production deployment guide.

## Prerequisites

The repository's [`.prototools`](../.prototools) file is the source of truth for Go, Node.js, pnpm and Moon versions. At the time this guide was written, it specifies:

| Tool | Version |
| --- | --- |
| Go | 1.27.5 |
| Node.js | 24.24.0 |
| pnpm | 12.30.1 |
| Moon | 2.6.6 |

The CI workflow also uses Atlas v1.4.0. Install Atlas and Docker with a Compose version supporting `up --wait`. PostgreSQL and Valkey are provided by the repository's Compose configuration; no standalone host installations of these services are required.

If using proto, install the configured toolchain from the repository root with `proto install`. An equivalent local version manager is fine if it supplies the same versions.

## Clone and install dependencies

```bash
git clone https://github.com/codify-studios/swellfin.git
cd swellfin

go mod download
pnpm install --frozen-lockfile
```

Contributors without write access should clone their fork instead.

## Configure the development environment

From the repository root, create a local environment file if one does not already exist:

```bash
test -e .env || cp .env.example .env
```

Review `.env` before using it. The example uses these local addresses and ports:

| Service | Address |
| --- | --- |
| Go server | `127.0.0.1:8080` |
| PostgreSQL | `127.0.0.1:55432` |
| Valkey | `127.0.0.1:56379` |
| Vite development server | Address printed by Vite (normally `localhost:5173`) |

The relevant configuration includes:

- `SWELLFIN_HTTP_ADDR` for the HTTP server.
- `SWELLFIN_POSTGRES_USER`, `SWELLFIN_POSTGRES_PASSWORD`, `SWELLFIN_POSTGRES_DB`, `SWELLFIN_POSTGRES_PORT` and `SWELLFIN_DATABASE_URL` for PostgreSQL.
- `SWELLFIN_VALKEY_PASSWORD`, `SWELLFIN_VALKEY_PORT` and `SWELLFIN_VALKEY_URL` for Valkey.
- `SWELLFIN_SESSION_COOKIE_SECURE` for session cookie security.

Keep database URLs containing shell special characters such as `&` quoted in `.env`, as shown in `.env.example`. The example credentials are for local development only. Never commit your real `.env` file.

For local development over plain HTTP, explicitly set `SWELLFIN_SESSION_COOKIE_SECURE=false` in your local `.env` if necessary. Keep secure cookies enabled for HTTPS and non-development environments.

## Start PostgreSQL and Valkey

```bash
docker compose --env-file .env \
  -f deploy/compose/compose.dev.yml \
  up -d --wait --wait-timeout 120
```

The Compose file starts PostgreSQL 19 and Valkey 9, binds the ports to the loopback interface and persists development data in named volumes.

Check health and status:

```bash
docker compose --env-file .env \
  -f deploy/compose/compose.dev.yml ps
```

## Apply database migrations

Run the existing migrations against the configured development database. The subprocess exports the local environment without changing the environment of your outer shell.

```bash
(
  set -e
  set -a
  . ./.env
  set +a

  atlas migrate apply --env local
  atlas migrate status --env local
)
```

The equivalent Moon migration tasks are `backend:migrate-apply` and `backend:migrate-status`.

## Initialize the first account and workspace

Use the administration CLI on a new database to create the first workspace owner:

```bash
go run ./cmd/cli setup \
  --email owner@example.com \
  --name "Local Owner" \
  --workspace "Local Workspace" \
  --slug local
```

Follow the CLI prompts to complete setup. Use a password you choose locally, not a credential embedded in source control or documentation. Replace the example email and workspace metadata as appropriate. Do not repeatedly initialize an existing account or workspace.

For supported options, run `go run ./cmd/cli setup --help`.

## Start the application

Run the Go server and web application in separate terminals from the root of the repository:

```bash
moon run backend:dev
```

```bash
moon run web:dev
```

Open the address printed by Vite and sign in with the account created during setup. The Vite development proxy forwards authentication requests and WebSocket traffic to the Go server.

## Quality checks

Run backend formatting, linting and tests:

```bash
moon run backend:format
moon run backend:lint
moon run backend:test
```

The backend test task is equivalent to `go test ./...`. Tests requiring PostgreSQL or Valkey may be skipped if their test environment variables are absent. A successful unit-only test run does not demonstrate that integrations have passed.

Run the combined web quality checks:

```bash
pnpm --dir apps/web check
```

This checks formatting, runs Oxlint with warnings treated as failures, and performs TypeScript compilation and a Vite production build. All automated unit and integration tests are written in Go; the web commands are quality checks, not a separate test framework.

## Isolated integration tests

The integration suites use `SWELLFIN_TEST_DATABASE_URL` and `SWELLFIN_TEST_VALKEY_URL`. Never point these variables at development or production data.

The following subshell reuses the Compose configuration with a separate project name, separate ports and a fresh `swellfin_test` database. It applies the migrations, runs all Go tests without cached results and deletes **only the temporary test stack and its volumes** when the subshell exits.

Run it from the repository root with Bash or Zsh. The example ports `55433` and `56380` must be available. Do not run multiple copies on the same ports at the same time.

```bash
(
  set -e

  export SWELLFIN_POSTGRES_PORT=55433
  export SWELLFIN_POSTGRES_USER=swellfin
  export SWELLFIN_POSTGRES_PASSWORD=swellfin_test_postgres
  export SWELLFIN_POSTGRES_DB=swellfin_test

  export SWELLFIN_TEST_DATABASE_URL='postgres://swellfin:swellfin_test_postgres@127.0.0.1:55433/swellfin_test?sslmode=disable&search_path=public'
  export SWELLFIN_DATABASE_URL="$SWELLFIN_TEST_DATABASE_URL"

  export SWELLFIN_VALKEY_PORT=56380
  export SWELLFIN_VALKEY_PASSWORD=swellfin_test_valkey

  export SWELLFIN_TEST_VALKEY_URL='redis://default:swellfin_test_valkey@127.0.0.1:56380/0'
  export SWELLFIN_VALKEY_URL="$SWELLFIN_TEST_VALKEY_URL"

  compose=(docker compose --project-name "swellfin-test-$$" -f deploy/compose/compose.dev.yml)

  trap '"${compose[@]}" down --volumes --remove-orphans' EXIT

  "${compose[@]}" up -d --wait --wait-timeout 120

  atlas migrate apply --env local
  atlas migrate status --env local

  go test -count=1 -v ./...
)
```

The test passwords above are disposable local values, intentionally unrelated to real credentials. Do not remove the test project override or substitute a development database URL. GitHub Actions uses its own disposable infrastructure with the same test environment variables.

## Database schema changes

Ent schemas live under `internal/platform/database/ent/schema/`. When changing a schema:

1. Edit the schema definitions, not the generated Ent client directly.
2. Regenerate Ent code.
3. Generate an Atlas migration with a descriptive name.
4. Review the migration SQL and generated code before applying the migration.
5. Apply migrations to the development database and validate with the isolated integration tests.

```bash
moon run backend:generate
moon run backend:migrate-diff -- add_example_field
moon run backend:migrate-apply
moon run backend:migrate-status
```

Replace `add_example_field` with a name describing the actual change. Commit the schema, generated code, migration and updated migration checksum together.

## Dependency checks

Dependabot checks Go modules, pnpm packages, GitHub Actions and Compose images. CI additionally runs Go vulnerability analysis and pnpm auditing. To run the vulnerability checks manually from the root, using the same scanner version and severity threshold as the current workflow:

```bash
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
pnpm audit --audit-level high
```

Inspect the [CI workflow](../.github/workflows/ci.yml) and [Dependabot configuration](../.github/dependabot.yml) for the latest settings. These tools report known vulnerabilities; they cannot establish that the application is free of security issues.

## Stop development services

Stop both development processes with Ctrl+C, then stop infrastructure without deleting its volumes:

```bash
docker compose --env-file .env \
  -f deploy/compose/compose.dev.yml down
```

Do not add `--volumes` unless you intentionally want to delete all persisted development database and cache data.

## Contributing

See [CONTRIBUTING.md](../CONTRIBUTING.md) for branch conventions, pull requests, testing expectations and engineering conventions. Use [SECURITY.md](../SECURITY.md) for confidential vulnerability reporting.
