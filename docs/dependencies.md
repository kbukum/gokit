# Dependency audit

gokit keeps its third-party surface small and permissively licensed. Every non-stdlib dependency is justified here, scanned for known vulnerabilities by `govulncheck` (see [`SECURITY.md`](../SECURITY.md) and `.github/govulncheck-suppressions.json`), and checked against a permissive license allow-list by [`scripts/check-licenses.sh`](../scripts/check-licenses.sh) in CI.

## Policy

- **Least surface.** Core packages (root `go.mod`) stay dependency-light; heavy dependencies live behind their own sub-module `go.mod` so consumers only pull what they use.
- **Permissive and weak-copyleft licenses only.** The license gate accepts Apache-2.0, MIT, BSD-2/3-Clause, ISC, and similarly permissive terms, plus MPL-2.0 (weak, file-level copyleft) and CC0-1.0 (public-domain dedication). Strong copyleft (GPL/LGPL/AGPL) and unknown licenses fail CI. Adding an SPDX id to the allow-list in `scripts/check-licenses.sh` requires a maintainer sign-off recorded here.
- **Maintained.** A direct dependency with no upstream release in over a year must carry a written rationale in this file or be replaced. Deprecated-by-design modules that we do not import are documented as suppressions rather than kept as live dependencies.
- **Audited on entry.** Every new direct dependency is justified in the table below when it is added.

## Direct dependency decisions

These third-party modules live in opt-in sub-modules so the core stays clean.

| Module (sub-module) | Dependency | License | Why |
| --- | --- | --- | --- |
| `storage/gcs` | `cloud.google.com/go/storage`, `cloud.google.com/go/auth`, `google.golang.org/api` | Apache-2.0 / BSD-3-Clause | Google's official Cloud Storage SDK — the only supported way to talk to GCS with correct auth, resumable uploads, and retries. |
| `vectorstore/qdrant` | `github.com/google/uuid` | BSD-3-Clause | Point-ID generation for the Qdrant adapter; the adapter itself reuses the first-party `httpclient`, so no vendor client SDK is pulled in. |
| `database/sqlite` | `gorm.io/driver/sqlite`, `gorm.io/gorm` (→ `github.com/mattn/go-sqlite3`) | MIT | SQLite backend for the shared GORM-based `database` layer. `mattn/go-sqlite3` is **CGO** (needs a C toolchain to build); it is isolated in this sub-module so CGO never leaks into the core. |
| root (`util`) | `github.com/zeebo/blake3` | CC0-1.0 | BLAKE3 content hashing (`util.ContentHasher`), the canonical content-identity hash across the toolkit. Licensed under the CC0-1.0 public-domain dedication (more permissive than MIT); allow-listed with maintainer sign-off. |

Dependency-free modules:

- `media` — pure standard library (`image`, `image/jpeg`, `image/png`, …); heavy audio and video work is out of scope, so no codec libraries are vendored.
- `cli` — standard library only (`fmt`, `os`, `flag`); the CLI is the one place stdout is expected.
- `dataset` — standard library only.

## Version constraints

The minimum supported toolchain is the `go` directive in the root `go.mod`. Dependency updates are candidates, not automatic approvals: build, test, vulnerability, and license gates must pass before adopting them.

`toven vuln` and CI use the same suppression-aware scanner. It scans each selected module independently (`GOWORK=off`) using symbol-level source analysis and fails on unsuppressed imported advisories as well as reachable ones. The wrapper controls the scan level and mode and verifies them in the output, so reduced-detail scans cannot bypass reachable-advisory controls. Malformed or incomplete scanner output fails the gate. Security, licenses, fuzz, and integration jobs run on pull requests, merge queues, and main; the aggregate gate rejects skipped jobs when Go or CI inputs changed.

| Dependency | Selected version | Constraint |
| --- | --- | --- |
| `k8s.io/kube-openapi` | `v0.0.0-20260721132016-d427ff9ee9ad` | The revision required by [Kubernetes apimachinery v0.37.4](https://github.com/kubernetes/apimachinery/blob/v0.37.4/go.mod). Newer development snapshots use structured-merge-diff/v7, incompatible with the released libraries' v6 schema types. |
| `github.com/segmentio/asm` | `v1.1.5` | Latest MIT-licensed patch used by MCP's JSON dependency. [v1.2.1 uses MIT-0](https://github.com/segmentio/asm/blob/v1.2.1/LICENSE), which the current scanner does not classify and the allow-list does not approve. This is a tooling/policy constraint, not a missing upstream license; adoption needs scanner support and maintainer approval. |

Tool versions are pinned in the [Makefile](../Makefile), [`scripts/install-tools.sh`](../scripts/install-tools.sh), and the lock files under [`scripts/`](../scripts/). `make tools` builds the Go tools with at least the `go.mod` toolchain so they can analyze the repository's language version.

## Known suppressions

`GO-2026-5932` (`golang.org/x/crypto/openpgp`) is suppressed across all modules: the flagged package is deprecated-by-design and never imported by gokit, so it is not reachable. See `.github/govulncheck-suppressions.json` for the full rationale and expiry.
