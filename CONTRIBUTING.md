# Contributing to swellfin

Thank you for your interest in contributing to swellfin!

swellfin is an early-stage, open-source application delivery and operations platform. Contributions that improve functionality, stability, security, documentation and developer experience are welcome.

## Before you start

- Read the [README](README.md), [development guide](docs/development.md) and [roadmap](ROADMAP.md).
- Check the existing [issues](https://github.com/codify-studios/swellfin/issues) and [milestones](https://github.com/codify-studios/swellfin/milestones).
- Discuss substantial changes, new dependencies or architectural decisions in an issue before implementing them.
- Report vulnerabilities privately, as described in the [security policy](SECURITY.md), rather than in public issues.

## Development workflow

1. Fork the repository if you do not have write access.
2. Clone your repository and keep `main` up to date.
3. Create a focused branch, such as `feat/project-details`, `fix/session-validation` or `docs/development-guide`.
4. Follow the [development guide](docs/development.md) to start the local services and application.
5. Implement the change and add the relevant Go tests.
6. Run the quality checks and, where applicable, the isolated integration tests.
7. Open a pull request targeting `main` and reference the related issue.

The main branch is protected. Pull requests must pass the Backend, Web and Dependencies checks and resolve review conversations before merging. Direct pushes and force-pushes to `main` are not permitted. Squash merges keep the history focused on completed changes.

## Engineering conventions

### Backend

- Keep domain logic in `internal/modules/`, shared infrastructure in `internal/platform/` and protocol-specific behavior in `internal/transport/`.
- Enforce session validation, workspace isolation and role-based permissions on the server. Never trust a client-supplied actor identity or frontend permission check.
- Use context-aware operations and structured logging; avoid logging credentials, tokens or secret values.
- Persist required audit events in the same transaction as the corresponding state change.
- Publish realtime change notifications after a successful database commit.
- Generate Ent code from schema definitions rather than manually editing generated files. Commit the generated changes and versioned Atlas migrations with schema changes.

### Web application

- Reuse existing UI components, theme conventions and navigation patterns.
- Keep queries scoped to authenticated identity and workspace where necessary.
- Handle loading, empty, offline and error states explicitly.
- Treat RPC responses and query results as authoritative; synchronize data when relevant realtime events arrive.
- Keep frontend formatting, typing, linting and production builds clean.

### Testing

All automated unit and integration tests are written in **Go**. Do not introduce JavaScript or TypeScript test frameworks for this project.

Cover successful operations, invalid input, permission boundaries, cross-workspace isolation and transaction failures where relevant. Integration tests must use dedicated test infrastructure, not an existing development or production database or cache. The [development guide](docs/development.md#isolated-integration-tests) provides a reproducible test environment.

## Quality checks

From the repository root:

```bash
moon run backend:format
moon run backend:lint
moon run backend:test
pnpm --dir apps/web check
```

The default backend test task may skip integrations if their service environment variables are not configured. Run the isolated integration tests before submitting backend changes that affect persistence, sessions or realtime behavior.

## Commits and pull requests

Use concise English commit messages, following the existing Conventional Commits style where practical:

```text
feat: implement project details
fix: enforce workspace membership
docs: improve local development setup
test: cover subscription expiration
ci: update quality checks
```

A pull request should describe the problem, the proposed solution, relevant test coverage, and any migration, security or compatibility implications. Attach screenshots for meaningful UI changes. Use `Refs #123` for related work or `Closes #123` when the pull request fully resolves an issue.

Keep dependency updates reviewable. Dependabot proposes updates, and vulnerability scans run in CI; a green scan does not replace code review or security judgment.

## License

By contributing, you agree that your contribution will be distributed under the project's existing license. See [LICENSE](LICENSE).
