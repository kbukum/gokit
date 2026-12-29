# gokit

Multi-module Go infrastructure library, pre-1.0. Core packages share the root `go.mod`; heavy adapters have their own modules. Rules live in the [engineering standard](engineering.md); this file holds only what is easy to get wrong.

## Rules

- Pre-1.0: fix root causes and update callers; no compatibility shims. For each defect choose Redesign, Align, Enhance, or Drop. Leave sound code alone.
- Put code where [Architecture](../docs/ARCHITECTURE.md) says; imports point down. Reuse or enhance the [concern owner](../docs/concern-owners.md); never fork it.
- Typed `AppError` with causes. No runtime panics, ignored errors, or success-shaped fallbacks. Inject registries, loggers, telemetry, policies, and clients; no `init()` I/O or mutable globals.
- Test first, deterministic, race- and shuffle-safe. Unit tests do not prove driver, TLS, process, or browser behavior.
- No hard-wrapped prose in Markdown or Go comments. Comments describe current behavior, not history.
- Never claim a rule is enforced unless a gate checks it. See [Enforcement](engineering.md#enforcement).
- Commit, amend, push, or open a PR only when authorized. Preserve user edits and the index. Keep plans in `tmp/<plan>/`.

## Commands

```bash
make hooks                             # once: pinned tools into .tools/ and Git hooks
make test M=<module> T=<pattern>       # one module, race + shuffle
make lint M=<module>                   # golangci-lint, one module
make test-affected BASE=origin/main    # changed modules and their dependents
make check                             # build, vet, test: acceptance
make quality                           # Markdown, links, workflows, secrets, scripts, tool audits
```

`make` needs [Toven](https://github.com/kbukum/toven) on `PATH`. `make help` lists every target. Versions come from `go.mod`, the Makefile, and CI; do not copy them into docs.

## Where to read

Load only the matching [skill](skills/README.md) and engineering sections.

| Change | Read |
| --- | --- |
| Package or module placement, imports, shared helpers | [Placement and reuse](engineering.md#placement-and-reuse) |
| Exported API, versioning | [Public API and stability](engineering.md#public-api-and-stability) |
| Errors, retries, remote calls | [Errors and resilience](engineering.md#errors-and-resilience) |
| Goroutines, components, registries | [Concurrency and lifecycle](engineering.md#concurrency-and-lifecycle), [Composition](engineering.md#composition) |
| Input, auth, crypto, paths, SQL, AI features | [Security and privacy](engineering.md#security-and-privacy), [security checklist](security-checklist.md) |
| Layout and naming | [Code style and structure](engineering.md#code-style-and-structure) |
| Tests, auth sessions | [Testing and proof](engineering.md#testing-and-proof) |
| Docs, changelog, dependencies, CI, release | [Documentation and consumer experience](engineering.md#documentation-and-consumer-experience), [Dependencies and supply chain](engineering.md#dependencies-and-supply-chain) |
| New module or backend | `new-module` or `new-backend` skill |
| Finishing any change | [Definition of Done](engineering.md#definition-of-done) |
