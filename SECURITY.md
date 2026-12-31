# Security Policy

## Supported Versions

gokit is pre-1.0. Security fixes go to the latest release line.

| Version | Supported |
| --------- | ----------- |
| 0.3.x prereleases | :white_check_mark: |
| 0.2.x | :white_check_mark: until `v0.3.0` is released |
| < 0.2 | :x: |

## Reporting a Vulnerability

If you discover a security vulnerability in gokit, please report it **privately** using one of the following channels:

1. **Preferred**: [GitHub Security Advisories](https://github.com/kbukum/gokit/security/advisories/new) — opens a private disclosure thread visible only to maintainers.
2. **Alternative**: Email the maintainers (see [MAINTAINERS.md](MAINTAINERS.md)) with subject prefix `[SECURITY]`.

Do **not** open a public GitHub issue for security reports.

### What to Include

- A clear description of the issue and its potential impact.
- Steps to reproduce, including a minimal proof-of-concept if possible.
- The affected version(s) and platform(s).
- Any suggested mitigations or fixes.

### What to Expect

- **Acknowledgment** within 48 hours of your report.
- **Status update** within 5 business days with an assessment.
- **Fix timeline** communicated once the issue is confirmed.
- **CVE assignment** for confirmed vulnerabilities affecting released versions, requested via GitHub Security Advisories.
- **Credit** in the release notes and the advisory (unless you prefer to remain anonymous).

### Disclosure Policy

- We follow [coordinated disclosure](https://en.wikipedia.org/wiki/Coordinated_vulnerability_disclosure).
- Please allow a reasonable embargo period (typically 90 days) before any public disclosure, extendable by mutual agreement when a fix requires coordination across downstream consumers.
- Once a fix is released, the advisory is published and CVE details are made public.

## Security Best Practices for Users

When using gokit in production:

- Stay on a supported release and keep your dependencies current.
- Use the `encryption` package for sensitive data at rest.
- Configure TLS via the `security` package for all network communication — never set `InsecureSkipVerify: true` in production.
- Never commit secrets — use environment variables or secret managers.
- Review `gosec` and `govulncheck` findings regularly (`make lint` includes `gosec`; CI runs `govulncheck` per module on every push).
- Authenticate the original request with the typed auth chain before HTTP/Connect/SSE dispatch. Credentials belong in secure host-only session cookies or supported headers, never URLs. Optional authentication accepts missing credentials only; invalid, duplicate or mixed credentials fail closed. Unsafe cookie requests require signed CSRF.

Threats, trust boundaries, and secure defaults are described in the [security model](docs/security-model.md).

## Supply Chain

- All GitHub Actions used in CI are pinned to commit SHAs (see `.github/workflows/`). No gate checks this yet.
- Dependency updates are automated via Dependabot (`.github/dependabot.yml`).
- Module Go versions are kept consistent across all sub-modules; a step in the CI `gate` job enforces this.
- Every dependency's license is checked against an allow-list on each push (`scripts/check-licenses.sh`); strong copyleft (GPL/LGPL/AGPL) and unknown licenses fail CI. New direct dependencies are justified and audited in [`docs/dependencies.md`](docs/dependencies.md).
