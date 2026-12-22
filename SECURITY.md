# Security Policy

We take security seriously and welcome responsible vulnerability reports for swellfin.

## Development status

swellfin is currently in early development and has no supported production release. The project's current goal is to identify and resolve security issues in the active development branch. We do not yet provide a long-term support policy, a fixed remediation SLA or a guarantee of production readiness.

## Reporting a vulnerability

Please use GitHub's private vulnerability reporting feature:

**[Report a vulnerability privately](https://github.com/codify-studios/swellfin/security/advisories/new)**

If the form is not available, visit the [repository security page](https://github.com/codify-studios/swellfin/security) and request a private reporting channel from the maintainers without disclosing sensitive details publicly.

Do not disclose vulnerabilities, exploit details, credentials or sensitive information through public GitHub issues, pull requests or discussions.

Include, where applicable:

- A description of the vulnerability and its expected impact.
- The affected commit, version, component or configuration.
- Minimal, safe reproduction steps using an environment you control.
- Relevant sanitized logs or a suggested mitigation.

Remove credentials, personal information, session tokens and unrelated data before submitting a report. Do not access or modify other people's systems or data while investigating a vulnerability.

## Coordinated disclosure

Maintainers will review privately reported vulnerabilities, assess their impact and work on appropriate remediation. We aim to coordinate public disclosure after a fix or mitigation is available. The response time may vary according to maintainer availability and issue severity.

## Security practices

The project is designed around the following principles:

- Authenticate sessions and enforce authorization on the backend.
- Scope access to workspaces and verify membership and roles for protected operations.
- Use transactional audit records for security-sensitive changes as coverage is implemented.
- Never include credentials, session tokens or secret values in logs or realtime notifications.
- Use separate test infrastructure for automated integration tests.
- Review dependencies with Dependabot, Go vulnerability checks and pnpm audits.
- Require protected-branch CI checks for changes to `main`.

These practices reduce risk but do not constitute a security certification or guarantee that all vulnerabilities are detected. Consult the [roadmap](ROADMAP.md) and [issues](https://github.com/codify-studios/swellfin/issues) for planned security hardening.

Thank you for helping improve the security of swellfin.
