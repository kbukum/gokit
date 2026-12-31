# gokit engineering standard

The rules every change follows. Read the section your change needs; agents start at [copilot-instructions.md](copilot-instructions.md). Each topic has one owner, and other files link to it: [Architecture](../docs/ARCHITECTURE.md) (where code goes), [concern owners](../docs/concern-owners.md) (who owns a shared concern), [naming and structure](../docs/naming-and-structure.md), [test layout](../docs/TEST-LAYOUT.md), [security model](../docs/security-model.md), [versioning](../docs/VERSIONING.md), [releasing](../docs/RELEASING.md), and the [skills](skills/README.md) (procedures).

## Change workflow

- Discover, decide, implement completely, validate.
- For each real defect choose **Redesign**, **Align**, **Enhance**, or **Drop**, with a one-line reason. Leave sound code alone.
- gokit is pre-1.0. Fix root causes and update callers; no shims, wrappers, or kept-old-path hedges.
- Build the simplest design that fully solves the problem, consistent with how the rest of the repository does it.

## Placement and reuse

- Put code where [Architecture](../docs/ARCHITECTURE.md) says. Imports point down; a cycle or upward import is a defect.
- Before writing a helper, find the owner in [concern owners](../docs/concern-owners.md). Reuse it, or enhance it generically so every consumer benefits. Never fork a near-copy.
- Heavy external dependencies live in their own sub-module, never the root module.

## Public API and stability

- Keep the public surface small and typed. Export interfaces and constructors; keep implementations unexported unless callers need the type.
- No `any` in public APIs except for genuinely opaque values (JSON bodies, `ctx.Value`, DB scans, third-party contracts), each documented.
- Interfaces are small; extra capabilities are separate opt-in interfaces.
- Constructors take `...Option` or a cohesive config struct, following the owning package. A module's `Config` has `ApplyDefaults()` and `Validate()`.
- `context.Context` comes first and is never stored in a struct.
- A minor release may break APIs; patch releases do not. Breaking changes are listed in the [CHANGELOG](../CHANGELOG.md) under the [SemVer](../docs/policy/SEMVER.md) and [deprecation](../docs/policy/DEPRECATION.md) policies.
- A change to a core package's public surface reaches every sub-module, adapter, and consumer. List that impact first.

## Errors and resilience

- Return typed `AppError` values (RFC 9457) with typed codes and keep the cause (`%w`, `errors.Is/As/Join`). `errors.New(code, message)` derives the REST status; do not override it.
- `errors/rpc` owns the protobuf error details for Connect and gRPC. Decoded remote failures are not trusted public `AppError`s. Validation errors expose semantic violation reasons, not validator rule IDs.
- No runtime `panic`, `log.Fatal`, ignored errors, or unchecked type assertions. `Must*` is only for compile-time-safe construction.
- Never return a zero value with a `nil` error on a real failure.
- Every remote call is bounded by a `context.Context` deadline. Retry only idempotent operations, with bounded jittered backoff, one retry owner, and server delays as minimums, through [`resilience`](../resilience/).

## Concurrency and lifecycle

- Every goroutine has an owner, cancellation, and a shutdown path.
- Channels, queues, buffers, and concurrency are bounded, with documented backpressure.
- Components drain in-flight work on shutdown within a bound. `Start`/`Stop`/`Health` ordering goes through the component registry.
- Do not hold a lock across blocking work.

## Composition

- Registries and policies are created and injected explicitly; config selects a registered adapter.
- No `init()` side effects, import-time I/O, or mutable package-level registries. Inject loggers, tracers, and clients.
- A backend adapter registers through an explicit `Register(registry)` call. The core package keeps a lean in-memory or local default.
- Providers are `RequestResponse`, `Stream`, `Sink`, and `Duplex`; cross-cutting behavior composes as `Middleware[I, O]` chains.

## Security and privacy

- Validate untrusted input at every trust boundary and bound every read.
- Secure by default, least privilege. Parameterized SQL only. Subprocesses are argv-only through [`process`](../process/) with an isolated environment and bounded output.
- Credentials go in headers or the secure browser-session contract, never in URLs, logs, fixtures, or retained artifacts.
- Cryptography comes from [`encryption`](../encryption/) and [`security`](../security/). Reject `alg: none`; check JWT `exp`, `iss`, and `aud`.
- Confine paths under a root and reject symlink escapes through [`fs`](../fs/).
- Minimize, redact, and retention-bound sensitive data.

The [security model](../docs/security-model.md) describes threats; the [security checklist](security-checklist.md) maps each claimed property to its proof.

## AI and model features

- Model output and retrieved context are untrusted input; enforce structured, validated outputs.
- Tool calls are least privilege; destructive actions need a human gate.
- Version prompts and models, and gate changes on evals.

## Code style and structure

- Every package has a declare-only `doc.go`: package clause and package docs, no declarations or imports.
- Split by concern. A mixed-concern file past about 350 code lines, or a package with more than 10 non-test files in separable groups, is a signal to split; a cohesive file may stay large.
- Reduce a long signature with a request struct or options instead of hand-wrapping it.
- No dead or commented-out code or speculative scaffolding. TODOs link a tracked issue.

Naming and layout detail: [naming and structure](../docs/naming-and-structure.md).

## Testing and proof

- Test first. Every fix has a regression test. Tests assert behavior and public contracts, including failure paths, not private fields or call order.
- Tests are deterministic: inject clocks (no `time.Sleep` waits), seed randomness, use `t.TempDir` and `t.Setenv`, and no real network in unit tests. Wall-clock deadlines are hang guards, far above normal latency.
- Tests that run git must not inherit repository variables such as `GIT_DIR`, which hooks export: use `gitenv.Isolated` or `process.Command.UnsetEnv`. Without this, a fixture rewrites the real repository.
- Reuse [`testutil`](../testutil/README.md) and the area's test helpers instead of inline fakes.
- Parsers, validators, codecs, schema, and auth/JWT code have fuzz targets.
- Coverage floors are 80% per module (Toven; a few modules ratchet in [`toven.toml`](../toven.toml) and may only rise). Codecov status checks hold 80% per package, 85% for `errors`, `auth`, `authz`, `security`, `resilience`, and `encryption`, and 85% on the patch ([`codecov.yml`](../codecov.yml)).

### Real adapter proof

Unit tests and builds do not prove driver, TLS, process, container, or browser behavior.

- Runtime test-environment and adapter changes use real loopback, file, and container checks through the adapter test helpers, `testutil` cleanup, and `component/testutil` lifecycle doubles. Reset fixture data with requests quiesced; keep handlers and migration metadata. Required PostgreSQL checks fail when Docker is missing; fake migration drivers and in-memory AutoMigrate prove orchestration only. A forced shutdown is a failure. Record the commands, limits, and cleanup outcome.
- Authentication changes prove the real HTTP, Connect, and SSE session lifecycle through [`auth/testhost`](../auth/testhost/README.md) over trusted HTTPS with no verification bypass or weaker cookies. Reset before sign-in; never restore saved browser credentials against reset state. Cover duplicate, mixed, and invalid credentials, unsafe-cookie CSRF, unavailable storage, rotation and logout races, and local and cross-instance stream teardown.

## Documentation and consumer experience

- pkg.go.dev is the public API documentation: every exported identifier has a doc comment starting with its name.
- Lead with the reader's task; keep detail only where correct use, contracts, safety, or verification need it.
- A behavior change updates its godoc, package README, examples, and CHANGELOG together. Adding, renaming, or removing a module also updates its `toven.toml` group and [MODULE-INDEX](../docs/MODULE-INDEX.md) (`make module-index`).
- Comments explain why and describe the code as it is now. No history, plans, or fix narration.
- Markdown and Go comment prose is not hard-wrapped.
- Changelogs summarize outcomes and keep breaking changes visible.

## Dependencies and supply chain

- Each new dependency is necessary, maintained, license-compatible, and free of open advisories; check primary sources and record direct decisions in [dependencies](../docs/dependencies.md).
- New modules join the right `go.work` files and Toven group.
- Triage `govulncheck` findings in [`govulncheck-suppressions.json`](govulncheck-suppressions.json) with a reason and expiry; never silence them.
- Pin Actions by commit SHA with minimal job permissions; pin tools to exact versions with checksums or lock files.
- Release artifacts are signed with cosign and carry an SBOM and provenance ([Releasing](../docs/RELEASING.md)).

## Enforcement

Rules checked by a gate. CI's `CI Status` job requires the gate, repository checks, check, cross-platform check, lint, security, fuzz, licenses, and integration jobs. [Git hooks](../.pre-commit-config.yaml) (`make hooks`) run the fast checks on commit and tidiness, lint, and affected tests on push.

| Rule | Gate |
| --- | --- |
| Formatting, lint, gosec, selected import bans | `make lint` ([`.golangci.yml`](../.golangci.yml)) |
| Module-to-domain dependency direction | Toven `[groups.*].guardrails.allow_groups`, on every Toven run |
| Build, vet, race and shuffle tests, module coverage floor | `make check`, `make test-coverage` |
| Tidy modules, replace graph, one Go version | `make tidy-check`, `make replace-check`, CI gate job |
| Known vulnerabilities, dependency licenses | `make vuln`, `make licenses` |
| Fuzz targets run | `make fuzz` (CI shards) |
| Real Docker integration | `make test-integration` |
| Workflow syntax, security, SHA-pinned actions | `make actionlint zizmor` |
| Markdown style, offline links and anchors | `make markdown-check` |
| No committed secrets | `make secrets` (gitleaks over history) |
| Agent guard hook | `make guard-test` |
| One `[Unreleased]` changelog section | `make changelog-check` |
| Known vulnerabilities in pinned tools | `make tools-audit` |
| Release signing, SBOM, provenance | [`release-artifacts.yml`](workflows/release-artifacts.yml) |

`make structure` (declare-only `doc.go`, large files, test-file suffixes) runs in CI but is advisory.

## Known gaps

Written rules that no gate checks, open to revisit:

- **Root-module package layering.** depguard bans only selected edges; the full [layer table](../docs/ARCHITECTURE.md#package-layers) is checked in review.
- **No `init()`, global registries, or runtime panics.** Review only.
- **`doc.go` presence and godoc on exports.** `make structure` only reports `doc.go` content.
- **MODULE-INDEX freshness.** Regenerated by hand.
- **External links.** `make markdown-check` is offline.
- **Mutation testing.** `make mutation` runs weekly and reports; it never blocks.

## Definition of Done

- [ ] Code sits in the right layer and reuses the canonical owner.
- [ ] Public API is minimal and typed; breaking changes are in the CHANGELOG.
- [ ] Errors keep causes; no runtime panics, ignored errors, or success-shaped fallbacks.
- [ ] Goroutines, queues, retries, and remote calls are owned, bounded, and cancellable.
- [ ] Inputs are validated at trust boundaries; no secrets in source, logs, or URLs; the security checklist holds.
- [ ] Behavior has deterministic tests, including failures, and real adapter proof where required.
- [ ] Scoped gates pass, and `make check` passes for acceptance.
- [ ] Godoc, READMEs, examples, MODULE-INDEX, and CHANGELOG match the change.
- [ ] New dependencies are justified and clean under `make vuln` and `make licenses`.
