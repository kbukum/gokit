# Changelog

Notable changes follow [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **modelhub**: new module that reads model metadata without downloading weights. `oci` resolves registry model artifacts (sha256-verified manifests with bounded annotations, CNCF ModelPack and Docker model configs, weight and vision projector sizes, bounded tags, blob byte ranges) and reads a tag's digest by HEAD, which does not count as a pull, with cached anonymous bearer tokens learned from the registry or a repository challenge; `dockerhub` lists a namespace's repositories with pull and star counts and each repository's tags with digests and download sizes from the Docker Hub API; `huggingface` searches the Hub, skipping and counting malformed items, and reads model details, file sizes, licenses and gating, and file byte ranges; `gguf` parses a GGUF header under strict, fuzzed limits (context length, layers, attention numbers including the sliding window, multi-token prediction layers that mark a draft-only file, license, quantization) and never executes its content; `memory` estimates weights plus key-value cache from header numbers, sizing sliding-window layers as llama.cpp does and refusing an implausible layer count before sizing anything by it. Clients require an injected `httpclient.Adapter` with an endpoint policy, take an injected clock, bound every body while streaming it, retry only reads, and fail with typed `AppError`s.
- **workload/lmstudio**: `Downloader` starts a download (`POST /api/v1/models/download`, never retried), reads job status with bounded retries, and follows progress on an injected clock. It does not implement `workload.ModelPuller`: LM Studio has no API to cancel a download, so stopping the follow leaves the download running. `Config` accepts an injected `HTTP` adapter, `Clock` and `PollInterval`.
- **httpclient**: `Config.EndpointRedirects` follows up to that many redirects of GET and HEAD requests under an endpoint policy; each hop is checked against the policy; headers are kept while every hop stays on the request's exact origin, and from the first hop that leaves it only `Accept`, `Range` and `User-Agent` are carried. Redirects stay refused by default. A `DoStream` status error now carries the response headers in `Error.Header`, so callers can honor `Retry-After` and auth challenges.
- **resilience**: `RetryConfig.Clock` drives backoff waits and the elapsed-time budget, so retries are testable on a fake clock.
- **connect/client**: `Unary` makes one unary call and returns its validated response, and `CallFailure` turns a failed call into the outage mapping or the peer's typed error, so module clients stop copying the same call pipeline.
- **cli/command**: `Program` runs a command tree on the standard `flag` package: global and command flags in any order, help with examples, typo suggestions for commands and flags, bash/zsh/fish completion scripts and usage errors that exit with `ExitUsage`. `ExitCode` keeps an error's own exit code.
- **cli/cienv**: `Detect` reads the CI provider, repository, commit, branch and pipeline from GitHub Actions, GitLab CI or a generic `CI=true`, as labels safe to record.
- **auth/apikey**: `Manager.RecordUse` records a validated key's last use at minute precision (`UseGranularity`), writing at most once a minute per key.
- **bench/stats**: `BootstrapMean` (mean with a seeded percentile bootstrap interval) and `BradleyTerry` (ranking from pairwise outcomes with seeded intervals).
- **llm**: `CompletionRequest.Seed`, `PresencePenalty` and `FrequencyPenalty`. OpenAI and Gemini send them; Anthropic refuses a request that sets them instead of dropping them.
- **fs**: `ReadZip` reads an untrusted zip held in memory, bounded by `ZipReadLimits` (members, bytes per member and in total, compression ratio). Unsafe, repeated or non-regular members are refused, and each refusal matches an `ErrArchive*` sentinel.
- **media**: `VerifyImage` fully decodes one still PNG, JPEG or WebP within `ImageLimits` (bytes, sides, pixels). The type comes from the bytes, structure and trailing bytes are checked, and SVG, HTML and polyglot files fail with a typed `ImageError` reason.
- **workload**: `ModelPuller` downloads a model and reports `PullProgress` (status, bytes done, total). `workload/dmr` and `workload/ollama` implement it; an error from the progress callback or a canceled context stops the pull, and a truncated or failed stream is never reported as success. `ollama.Lister` is now `ollama.Client`, with `Config.PullTimeout`.
- **workload/ollama, workload/lmstudio, workload/openaicompat**: model listers that describe each model a runtime holds as an `ai.Model`, through the shared `httpclient`, with an optional endpoint policy and header credential, bounded bodies and status-only errors. Ollama describes models a few at a time, and a model whose description fails, or is not reached before the caller's deadline, keeps its listed facts instead of failing the whole listing.
- **llm/providers/openai**: user messages send image parts as `image_url` content (a base64 data URL or an http(s) source); any other non-text part fails instead of being dropped.
- **llm/testutil**: `OpenAIServer` lists its models on `GET /v1/models`, accepts multi-part message content, and `vision-*` models name the color of a PNG image. `WithKeyless` answers without a bearer token, like a local runtime.
- **server/spa**: `Config.ImmutableDirs` caches every file beneath a fingerprinted build directory, such as Vite's `assets`, for one year, so a runtime-loaded build needs no manifest list.
- **database/postgres**: `Migrate` opens a short-lived connection with the migration login, applies a `SchemaPlan` and closes it, bounded per migration set.
- **server/spa**: `NewDir` serves a build directory as a lifecycle component that opens the confined directory on Start, closes it on Stop, reports health, and answers 503 while closed.
- **llm/testutil**: `OpenAIServer`, an OpenAI-compatible chat-completions HTTP fake that echoes the last user message with usage, streamed or not, counts calls per model, and fails `fail-*` models with 502.
- **server / server/middleware**: `NewAuthStages` and `Server.Authenticate` authenticate a request once, before tracing, so the same result decides access and whether to continue the caller's trace.
- **httpclient**: `Config.MaxConnsPerHost` caps connections per host, separate from the endpoint policy. The README lists every call budget.
- **tooling**: `make consumer-check CONSUMER=<dir>` builds and vets a consumer module against this checkout.
- **tooling**: `make fuzz`, `make fuzz-plan`, `make vuln`, `make licenses`, `make tidy-check` and `make actionlint` run the same checks as CI.
- **process**: `Command.UnsetEnv` removes named variables from the inherited environment.
- **tooling**: `make tools` installs the pinned repository tools into `.tools/`, and `make hooks` installs Git hooks that lint and scan staged changes and test affected modules before a push. `make quality` checks Markdown (lint plus offline links and anchors), workflows (actionlint and zizmor), secrets across history, the agent guard hook, the CI scripts and the tool dependencies; CI runs it on every change in the `Repository checks` job, which `CI Status` requires. `make mutation` mutation-tests security-relevant code, on a weekly schedule in CI.
- **connect**: `HeaderInterceptor` sets a fixed header, such as a service key, on every unary and streaming client call and replaces a caller's value.
- **resilience**: `ConcurrencyLimit` bounds concurrent work overall and per key without waiting; a slot is taken first and bound to its key once known, such as after authentication.
- **observability**: `ObserveGauges` registers observable gauges built with `Int64Gauge` and `Float64Gauge` under one callback, so values that belong together come from one snapshot.
- **util**: `AfterFunc` runs a function after a delay on a `TimerClock`; its stop prevents the call or waits for it to return, so the function never runs after stop.
- **messaging/nats/jetstream**: a durable, at-least-once adapter registered as `jetstream`. Publishes wait for the server's acknowledgement and deduplicate by message ID. Durable pull consumers acknowledge after the handler succeeds, redeliver with backoff, and never drop a message by default: a `DeliveryPolicy` with `MaxAttempts` must say whether to hand off (`OnDeadLetter`) or discard. A failed hand-off is retried without running the handler again, and `Bind` refuses a consumer that could lose a failed message. It also declares streams, replays retained messages in bounded pages, and reports receive status. `NewComponent` owns the client in a component registry; registry producers and consumers share one connection per request timeout, and a slow connect never blocks other timeouts or releases.
- **messaging/nats**: `Connect` opens a validated connection; `Config.PasswordFile` reads the password from a mounted secret at every connect, so a rotated password applies on reconnect. `Config.InboxPrefix` gives a client its own reply inbox, and `Config.UserInbox` derives it as `_INBOX.<username>`, so a broker user can be limited to its own replies. `Config.Validate` rejects a URL with a path, query or fragment, and a CA file with a cleartext URL.
- **messaging/nats/testutil**: `StartJetStream` runs a pinned, authenticated, hardened single-node JetStream server for integration tests; `WithUser` adds a user with limited rights and `Restart` restarts it on the same address.
- **database/testutil**: `InjectFaults` fails a chosen SQL statement on a gorm database, and `Faults.EveryStatement` fails each statement of an operation in turn, to prove that every failure is reported and rolled back.
- **database/migration**: `Session.Transaction` runs a transaction on the session's pinned connection; canceling its context stops the statements while the rollback stays on the caller's goroutine.
- **bench**: `SummarizePerformance` summarizes externally collected measurements into the same `latency_ms`, `ttft_ms`, throughput, `failure_rate` and `usage_tokens` metrics a run reports, through `PerformanceSummary.Metrics`.
- **llm**: `Config.EndpointPolicy` applies the httpclient endpoint policy to model calls: operator origin grants, DNS-at-dial checks, and refused redirects, proxies and implicit retries.
- **server/middleware**: `StreamWriteDeadline` bounds each write and flush of a long-lived streaming route and disarms the deadline while idle, so the server's `WriteTimeout`, an absolute deadline per HTTP/2 stream, no longer resets healthy streams.
- **encryption**: `WithKeyMaterial` derives message keys from random key material (32 bytes or more, such as mounted key files) with HKDF-SHA256 instead of PBKDF2, in envelope version 2, so each operation takes microseconds instead of tens of milliseconds. Passphrase and key-material ciphertexts never open each other; shared vectors keep the format identical to rskit.
- **storage/testutil**: `Conformance` checks write-once create, empty-object fencing, exact reads, not-found identity, delete and single-winner concurrent creates; local, in-memory and real S3 backends pass it.
- **database/postgres/testutil**: `Connect` and `Open` let many test binaries share one PostgreSQL server; connected fixtures drop only their own databases and roles, and a configured server never falls back to a container.
- **connect/client**: `Peer` owns one peer's HTTP client and availability as a lifecycle component, reporting health from real calls and releasing idle connections on stop.
- **connect/client**: `Interceptors` builds availability and timeout interceptors in the right order. Each part is optional, so a client can use timeouts alone. `Peer.Interceptors` adds the peer's availability.
- **messaging**: `ErrTerminal` marks a handler failure that redelivery cannot fix; adapters stop redelivering it and retry middleware stops retrying it.
- **security**: `WithEndpointDialBudget` sets how long an endpoint policy may spend dialing; the dial tries every resolved address.
- **storage/s3/testutil**: `WithImage` runs an immutable alternate artifact, such as a source-built server, without publisher-image fallback; shell-free HTTP readiness and a namespace-sharing listener probe support distroless images.
- **database/postgres/testutil / storage/s3/testutil**: owned container identities support private-network consumers without host-gateway routing.
- **storage**: atomic create-if-absent through `Create`/`CreateProvider` with a portable `ErrExists` identity; S3 (`If-None-Match`), local and in-memory backends implement it, and the component exposes `Create` and `Head`.
- **process**: bounded, explicitly race/coverage-instrumented child builds and live output observers; retained-child signals and exit-status observation preserve ownership and capture failures.
- **observability**: instance-owned Prometheus application/runtime export with bounded collection, private registries and lifecycle-owned reader teardown.
- **encryption / security / httpclient**: injected mounted-key resolution and immutable outbound endpoint grants enforce redaction, DNS-at-dial checks, hostname-verified TLS and redirect/retry refusal for restricted clients.
- **storage/s3**: mounted credential files and authenticated bucket-readiness checks; a separate real S3 fixture verifies scoped access, hardening and process-crash persistence.
- **encryption**: caller-supplied authenticated bindings prevent ciphertext from being moved between tenant, record or version contexts.
- **dataset/record**: cancellable JSONL parsing with explicit byte/record limits and refusal of ambiguous top-level fields or trailing values.
- **bootstrap**: typed module composition, dependency validation, named listeners, module-aware operator tasks, and application-owned health, metrics and diagnostics endpoints.
- **bootstrap/testutil**: module lifecycle, port capture, remote-contract validation, and shared implementation tests.
- **observability**: instance-owned tracing with bounded export, explicit provider injection, and lifecycle-managed shutdown.
- **connect / httpclient / server**: HTTP and RPC tracing, correlated errors, and typed unary forwarding.
- **auth/session**: server-side browser sessions with rotation, cross-instance revocation, CSRF protection, logout-driven stream cancellation, recent-authentication timestamps and batch lookup.
- **auth/lease**: bounded, renewable authorization leases for long-lived work.
- **auth/password**: bounded password workers and verification-cost limits.
- **auth/testhost / auth/apikey/apikeytest**: HTTPS integration fixtures and shared API-key store contracts.
- **cache / resilience**: bounded cache eviction, keyed rate limiting with lifecycle ownership, and bulkhead queues with injected clocks.
- **database/postgres**: PostgreSQL adapter, least-privilege schema provisioning, readiness audits, and isolated database fixtures.
- **database/migration**: schema-qualified migration sets, exact-version application, and coordinated migration sessions.
- **database/repository**: partition-scoped repositories with shared SQLite and PostgreSQL contracts.
- **database**: named components with initialization and readiness hooks.
- **connect/client**: peer availability tracking, transport-failure classification, unary and first-message timeouts, and redirect refusal for injected HTTP clients.
- **fs**: atomic exclusive file creation, bounded inter-process locks, and bounded secret-file reads.
- **util**: shared typed-nil dependency validation.

### Changed

- **docs**: contributor and agent guidance describes gokit on its own, adds `AGENTS.md`, `CLAUDE.md` and a security checklist that maps each claim to its proof, and fixes examples that no longer compiled.
- **bench/metric**: the LLM judge is redesigned. `NewJudge` takes a versioned `Rubric` and judges one output (`Score`) or two in both orders (`Compare`, a tie when the orders disagree), reference-free unless the rubric uses the expected answer, with text and media input. A reply that breaks the strict schema is a `no_verdict`, not an error or a score. `LLMJudge` now wraps a `Judge`, averages judged samples and counts `no_verdict`. `JudgePrompt`, `ParseJudgePrompt`, `DefaultJudgePrompt` and `JudgeVerdict` are removed.
- **ci**: every job runs the same `make` targets as local development through a pinned Toven. Coverage is measured per module in parallel under `-race` and blocks below each module's floor; test-support modules are measured only, and modules still below the floor are held at today's level. Fuzz targets run as balanced parallel shards, only for affected modules on pull requests, with a nightly longer run; integration runs only the modules that have integration tests; Go caches and each fuzz shard's corpus are saved from `main` only. Every job has a time limit, a fuzz time must be positive and fit a shard's budget, and a failed change-scope check fails the gate instead of skipping the Go jobs.
- **tooling**: `make test-integration` runs through Toven and builds the auth test host first; it fails when the integration module list cannot be found.
- **tooling**: domains are Toven `[groups.*]` in `toven.toml`, and Toven enforces their layering. `make check-<domain>` and `G=<domain>` on `build`, `vet`, `test`, `lint` and `test-coverage` run one domain; `toven groups` lists them. The root-module domains `core`, `patterns` and `crosscutting` are now `foundation`. `docs/MODULE-INDEX.md` reads its domains from Toven.
- **storage/local**: canceled conditional creates no longer publish files; copy and temporary-file ownership remain synchronous.
- **encryption**: unavailable or invalid mounted key material reports a cause-preserving dependency failure instead of misleading product not-found.
- **storage**: nonblocking fail-closed lifecycle injection, canceled initialization cleanup, and serialized owned backend teardown prevent unavailable or closing dependencies from appearing ready.
- **storage/s3**: instance-owned bounded HTTP connections, TLS 1.3, redirect refusal, no implicit SDK retries after ambiguous writes, and existence checks that keep authorization, cancellation and availability failures.
- **storage/gcs**: storage closes its owned client through `storage.Closer`; later operations fail instead of panicking.
- **storage/local**: `Create` stages incomplete data in a reserved `.gokit-staging` directory that is hidden from listings and cannot be used as a key.
- **process**: live output observers are serialized across stdout and stderr, so one writer can safely serve both and a failure stops both streams.
- **worker**: scheduled workers reject invalid/canceled startup and honor teardown deadlines while draining before dependencies.
- **bootstrap / database / logging**: clearer startup summaries, consistent component names, and optional banners for one-shot commands.
- **component**: phased, concurrent draining with reserved teardown time.
- **logging**: idempotent close and deadline-bounded exporter shutdown.
- **database/migration**: read-only version and readiness checks that require no migration lock.
- **fs / security**: bounded, regular-file reads for secrets and TLS material, with preserved I/O failures.
- **server**: shared safe HTTP error responses, validated TLS startup, and named server components.
- **connect/client**: strict URL and transport validation; redirects and cleartext downgrades are rejected.
- **errors / resilience / grpc**: consistent cancellation classification, explicit retry verdicts, and preserved remote retry delays.
- **auth / database**: stronger key validation, failure classification, and cancellation handling.
- **toolchain / dependencies**: updated Go toolchain, workspace dependencies, and pinned validation tools.
- **connect / auth / storage**: modern HTTP/2 transport, EC-key parsing, and service-account credential loading.
- **sse/testutil**: reusable test and benchmark helpers with failure-path coverage.

### Breaking Changes

- **httpclient**: the `httpclient/rest` package is removed; use `httpclient.Get`/`Post`/`Put`/`Patch`/`Delete`.
- **llm**: `Adapter.REST()` is replaced by `Adapter.HTTP()`.
- **stream**: `Executor`, `Step`, `StepResult`, `StepProgress` and `StepStatus` are removed; use `chain`.
- **worker**: `NewPipeline` fails when a stage emits no result or the final result has the wrong type; `KeyedPool` work no longer ends with the first submitter's context.
- **server**: component health is unhealthy before `Start` and after serving fails.
- **cache/redis**: a zero TTL applies `default_ttl` (from the store or cache config) and a negative TTL means no expiry, as in the other stores.
- **storage/local**: `List` matches key prefixes (not directories) and returns slash-separated keys; `Upload` replaces files atomically.
- **dag**: `Tool.Execute` returns node failures (unless the node continues), a run canceled during its last level returns the context error, and pipeline loaders reject path names and report parse errors.
- **stateful**: `Accumulator.Close` and `Manager.Close` take a context and deliver remaining values; automatic flush failures return `ErrFlushFailed` and keep the values, and nothing is auto-removed without `OnFlush`.
- **worker**: `DispatchStrategy` and `PoolConfig.Dispatch` are removed; supervised workers share the pool queue, unhealthy ones stop taking tasks, and with none left queued tasks fail.
- **provider**: `ResilienceState` and `ExecuteWithResilience` are removed; `BuildResilience` returns a `*resilience.Policy`. Cancellation errors are no longer wrapped as timeouts, and invalid configuration is rejected by `Policy.Validate`.
- **resilience**: `DefaultRetryIf` no longer retries typed client errors (as `DefaultIsFailure` classifies them); `WaitN` above the burst returns an error.
- **config**: only variables prefixed with the service name (`MY_SERVICE_...`, or `WithEnvPrefix`) override configuration, including `.env` values, and the implicit profile comes from `<PREFIX>_ENVIRONMENT`.
- **agent**: `Run` returns history save failures, joined with any run error. Memory policies and `SlidingWindowStore` may keep more than their limit to keep tool exchanges whole.
- **dag/cascade**: `Execute` returns `(result, trace, error)`; `CascadeTrace.Error` is replaced by `StageErrors`. Any node failure fails a stage without `ContinueWithPartial`, and a partial stage with no successful node fails.
- **stream**: canceled concurrent and time-aware operators return the context error instead of ending cleanly, failures stop `Merge` and `Parallel`, `Batch`'s timeout counts from the first value and applies while the source is idle, `SlidingWindow` rejects non-positive durations and emits trailing windows.
- **process**: `Run` and `Stream` kill the leftover process group of a failed or canceled call, and fail with an error wrapping `exec.ErrWaitDelay` when descendants keep output open past the grace period (`Run` previously reported this as a start failure).
- **messaging/kafka**: `Component.AddConsumer` takes a context and a managed consumer (`*messaging.ManagedConsumer` or `consumer.ManagedConsumer`) and returns an error; `consumer.AsRunner` is removed (use `messaging.AsRunner`). Handler failures are retried in place instead of ending `Consume`, `ErrTerminal` commits and skips, and a closed consumer returns `messaging.ErrClosed`.
- **messaging/rabbitmq**: queues are always durable and messages persistent (`QueueDurable` is removed; RabbitMQ 4 refuses transient queues). Publishing needs a routable queue; with an exchange, producers no longer declare queues. Queue names and consumer groups need an exchange, and group queues are named `group.topic`. Handler failures requeue instead of discarding and no longer end `Consume`.
- **messaging**: `DeadLetterProducer` publishes the original message with `x-dlq-*` headers instead of a redacted `DeadLetterEnvelope`; restrict DLQ topics like their sources. `BatchProducer.Send` returns `ErrBatchPending` when a triggered flush fails and rejects messages while a full batch is pending; closed producers return `ErrClosed`. `bridge.ConsumerAsStream` acknowledges on the next `Next`.
- **dataset**: `manifest.CacheStatusFor` takes only the name and configuration, and partial sources are no longer promoted to done near their ceiling. A failed resumable source now publishes its items. `record.FileTarget` appends to an existing file.
- **httpclient**: retries apply only to idempotent methods, or requests marked `Request.Idempotent` (`WithIdempotent`), and never to `io.Reader` bodies.
- **resilience**: typed client errors no longer count against circuit breakers; set `CircuitBreakerConfig.IsFailure` to change that.
- **auth/oidc**: GitHub and other numeric user IDs are exact integers (`123456789`) instead of float notation (`1.23456789e+08`). Migrate stored subjects by parsing the old value as a float and formatting it as an integer; values below 2^53 convert exactly. Non-integer IDs are an error.
- **encryption**: `NewService`, `NewChaCha20` and `New` require a passphrase of at least 15 bytes. Re-encrypt data sealed with a shorter one before upgrading.
- **authz**: invalid policies fail `NewEngine`; deny policies with missing attributes now deny.
- **mcp**: handler error text no longer reaches clients; return an `AppError` whose message is safe to show.
- **database**: list every filterable field in `AllowedFilters`; an empty list now rejects all filter conditions.
- **httpclient, vectorstore/qdrant, storage/supabase, auth/oidc**: cross-origin redirects now fail instead of being followed.
- **server**: proxies are not trusted by default; set `Config.TrustedProxies` to read forwarded client IPs. `allow_credentials` with `"*"` or no origins fails validation.
- **tool**: `Registry.Call` applies the tool's `WithToolPolicy` policy to the invocation itself, after schema validation, authorization and approval; callers that wrapped `Call` with `PolicyFor` must stop. `Call` takes `WithFallbackPolicy` and `WithAttemptTimeout` options.
- **ai**: `Model` is a descriptor with family, variant, digest, task, input and output modalities, and parameters. `Capabilities` fields are tri-state `Fact`s and `Known` values that record their `Source`; the zero value is unknown and never supported. `MaxInputTokens` and the `ReasoningTokens` flag are replaced by `ContextLength`, `Reasoning` and `Capabilities.InputBudget`, which `agent` uses for compaction.
- **workload**: `ModelInfo.Model` describes each listed model. **workload/dmr** fills it, reads human-readable sizes, accepts an `EndpointPolicy`, and `Error` no longer carries a response body.
- **messaging**: `NewManagedConsumer` validates its config and returns an error. It restarts only when `Restart` allows, bounds each message with `HandleTimeout`, reports outcomes to a `ConsumerObserver`, and keeps consuming after the Start context ends until Stop. Health is degraded while restarting or not receiving.
- **messaging/nats/jetstream**: `ErrTerminal` moved to `messaging.ErrTerminal`. `OnError` receives adapter failures only; handler errors stay with the handler and its observers. `NewComponent` validates and returns an error.
- **httpclient**: query strings must come from `Request.Query`, and errors redact them.
- **bootstrap**: `WithAdminMetrics` replaces `AdminConfig.Metrics`. `ReadyCheck` follows the same rule as `/readyz`. `Need` reports a type mismatch as an error, and port tasks report `ErrInvalidPortTask` or `ErrPortNotProvided`.
- **database**: `NewComponent(cfg, log, opts...)` takes construction-time options (`WithComponentName`, `WithDialect`, `WithConnectOptions`, `WithStartupCheck`, `WithInitialize`, `WithReadiness`, `WithHealthTimeout`, …); `WithStartupCheck` runs before `WithInitialize` and returns an error; the post-construction setters are gone. `Failure` is renamed `WrapFailure`.
- **database/postgres**: integration tests moved to the `database/postgres/testutil` module, so the adapter no longer depends on testcontainers.
- **resilience**: `NewKeyedComponent` returns `(*KeyedComponent, error)` and validates its config.
- **server/middleware / connect/client**: `StreamWriteDeadline` and `FirstMessageTimeoutInterceptor` use the system clock by default; inject a test clock with `WithStreamDeadlineClock` or `WithFirstMessageClock`.
- **fs**: `ReadSecret(path, SecretBounds{Min, Max})` replaces the positional bounds.
- **auth/lease**: `Set.Revoke` returns an error and refuses a nil match.
- **storage/s3**: `Endpoint` must be a credential-free origin without path, query or fragment and must use https unless the new `AllowInsecureDev` allows http. The unused `UseSSL` field is removed.
- **database/postgres**: `sslmode` `disable` needs the new `ConnParams.AllowInsecureDev`; the test fixtures set it for their local servers.
- **connect/client**: a client without TLS needs `AllowInsecureDev` for cleartext h2c; otherwise validation fails.
- **storage**: factories and `New` receive the caller's context so provider initialization respects startup cancellation and deadlines.
- **bootstrap / component**: typed lifecycle and rollback errors, single-use application lifecycles, and explicit resource ownership.
- **bootstrap / server**: listeners return registration errors; diagnostics move from server ownership to the application.
- **bootstrap / auth/session / connect/client**: consistent registration, authentication, and client-failure API names.
- **auth**: typed principals and fail-closed authentication chains replace ambiguous credential handling.
- **auth/session**: browser handlers use a validated backend port for local or remote session authorities.
- **auth/jwt**: explicit token profiles, validated key sets, injected clocks, and bounded rotation replace legacy token helpers.
- **auth/apikey**: explicit dependencies, atomic rotation, and one-way revocation replace mutable activation and rotation APIs.
- **auth/password / cache**: constructors validate configuration and return errors.
- **auth/lease / auth/session**: owned renewal workers and coalesced nudges replace synchronous renewal.
- **config**: explicit missing files and invalid profiles return errors; filesystem inspection preserves I/O failures.
- **database**: driver-independent connection preparation, explicit credentials, and error-returning lifecycle access replace legacy connection APIs.
- **database/migration**: drivers use schema-qualified version tables; custom SQL backends must support table-existence checks.
- **errors / validation / transports**: derived statuses, semantic violations, and a shared RPC codec replace the previous failure contract.
- **provider / process / resilience**: invalid construction returns errors rather than producing apparently available resources.
- **sse**: scoped, resumable events with bounded admission and replay replace the monolithic hub.
- **observability**: tracing requires explicit injection rather than global provider registration.
- **fs**: archive extraction rejects absolute member paths instead of normalizing them beneath the destination.

### Behavior changes

Defaults and rules that change what an existing app sees without a compile error:

- **security**: an endpoint policy's dial budget (DNS plus TCP) is 10s, up from 2s. Set it with `WithEndpointDialBudget`.
- **security**: shared address space (100.64.0.0/10), benchmarking and IETF protocol ranges need a private grant. NAT64 and 6to4 addresses are judged by the IPv4 address inside them.
- **httpclient**: endpoint-policy clients no longer cap headers and TLS at 2s or connections at 8 per host. `Timeout` bounds each attempt, and `MaxConnsPerHost` sets the cap for any client.
- **httpclient**: negative `Timeout` and `MaxResponseBodyBytes` fail at `New` instead of falling back to defaults.
- **database**: the default health timeout is 1s, up from 500ms.
- **messaging/nats/jetstream**: a consumer retries a failing message until it succeeds, unless `DeliveryPolicy.MaxAttempts` is set with a hand-off or discard.
- **connect/client**: `Interceptors` takes options only. A zero timeout is an error; leave the option out for no timeout.

### Removed

- **tooling**: `scripts/affected-domains.sh`; Toven selects affected modules.
- **tooling**: `domains.toml` and `scripts/check-domain.sh`; Toven groups replace them.
- **server/middleware**: `GinRequestLogger`; `RequestLogger` already logs every route at the server level.
- **auth/apikey**: standalone authentication middleware; API keys use the shared authentication chain.
- **database**: legacy tenant-scoping and session-setting helpers; use scoped repositories and transaction-local settings.
- **database**: untimed `Ping`; use context-aware `PingContext`.

### Security

- **auth/oidc**: ES256 tokens are verified as JWS `R || S` signatures on P-256 keys; valid ES256 ID tokens were always rejected before.
- **storage**: `ContentAddressableStorage` accepts only the exact lowercase hex digest of its hasher, so a "hash" such as `../x` can no longer read, delete or sign other objects.
- **encryption**: passphrases shorter than 15 bytes, including the empty string, are refused.
- **authz**: `NewEngine` rejects mistyped or incomplete policies, and deny policies apply when an attribute they test is missing instead of being skipped.
- **mcp**: tool, interactive tool, resource and prompt failures send clients only a typed error's public message; causes go to the audit sink and the logger (`handlers.WithLogger`). Interactive tools validate arguments on every round trip, so a client cannot skip validation by sending `inputResponses`.
- **database**: an empty `query.Config.AllowedFilters` allows no field instead of every column, and `FindOneBy` rejects unsafe column names, which allowed SQL injection.
- **httpclient, vectorstore/qdrant, storage/supabase, auth/oidc**: default clients refuse cross-origin redirects, so API key headers, client secrets and request bodies stay at the configured origin. `security.SameOriginRedirect` is the shared policy.
- **server**: CORS no longer echoes any origin with credentials, and responses send `Vary: Origin`. Gin no longer trusts every proxy, so forwarded headers cannot spoof the client IP used by rate limiting.
- **git**: CLI-backed operations reject revisions, targets and specs that start with `-` and pass them after `--end-of-options`, so a ref such as `--exec=…` or `--output=…` can no longer run commands or write files. `Grep` passes the pattern with `-e`.
- **agent**: tool calls go through `tool.Registry.Call`, so schema validation, authorization, sensitivity predicates and destructive-tool approval now apply. They deny by default.
- **ci**: workflows grant write permissions only to the jobs that need them and persist no checkout credentials, the release `set_version` input is validated instead of being spliced into a script, and the cosign installer pin now matches its release tag.
- **toolchain**: Go 1.27.5 and `golang.org/x/net` v0.64.0 resolve GO-2026-7037, GO-2026-7039, GO-2026-7049, GO-2026-7051 and GO-2026-7052 (`net/http`, `mime/multipart`, `httputil.ReverseProxy` and IDNA). Every module now requires Go 1.27.5.
- **dependencies**: `golang.org/x/net` v0.62.0 resolves GO-2026-6860 and GO-2026-6866 (`html` parsing and rendering).
- **dependencies**: `github.com/klauspost/compress` v1.20.2 resolves GO-2026-6865 (panic on two-block frames).

### Fixed

- **cache**: bounded file-store cleanup resumes where it stopped, so every expired entry is eventually removed.
- **storage**: the component health check contacts the backend instead of only building a URL.
- **chain / worker**: cleanups run after cancellation, coalesced work survives a canceled submitter, and pipelines no longer report success without a result.
- **server**: a handler panic under the request timeout no longer crashes the process.
- **discovery/consul**: registry and discovery calls honor their context, and watching a zero index no longer spins.
- **storage/local**: failed uploads and copies no longer leave partial objects, and prefix listing returns every matching key.
- **dag**: dependents of upstreams completed in earlier cycles are no longer skipped, failures and cancellation are no longer reported as success, and nested pipeline files are found.
- **stateful**: values are no longer dropped by failed flushes, expiry or close, and `Manager.Append` no longer fails on an accumulator that just expired.
- **worker**: supervised pools no longer strand a task behind a busy worker or run tasks on unhealthy workers.
- **resilience / provider**: rate limits below one per second no longer block every call, client errors are no longer retried, and concurrent `Stateful` calls no longer lose updates.
- **config**: ambient variables such as `PATH` or `NAME` can no longer override configuration files.
- **agent**: stopped runs and compaction no longer leave tool calls without results, and history save failures are no longer ignored.
- **dag/cascade**: failed or empty stages no longer overwrite earlier results with zero values or report success.
- **stream**: operators no longer close a source while its `Next` runs, report truncated streams as success, or swallow source and close errors.
- **process**: a grandchild holding output open can no longer block `Stream` past its deadline, and canceled or failed runs no longer leave descendants running.
- **messaging/kafka**: a handler error no longer ends consumption or lets a later offset commit past the failed message, `Component.Stop` no longer deadlocks on callbacks or ignores its context, managed consumers restart after failed commits, and a closed reader no longer loops forever.
- **messaging/rabbitmq**: messages are no longer misrouted between topics, lost on unconfirmed publishes or discarded on handler errors, and dead channels are replaced.
- **messaging**: failed redeliveries are no longer dropped by deduplication, dead letters can be replayed, batches survive publish failures and the batch timer keeps firing, bridged consumers neither acknowledge early nor report errors as end of stream, and shutdown no longer dead-letters messages.
- **dataset**: resumed runs no longer skip items that were never published, later runs no longer overwrite earlier records, and a canceled collection returns an error.
- **httpclient**: a retried POST no longer repeats side effects, and a retry can no longer send an empty body that the server accepts as success.
- **resilience / httpclient**: 404s and other client errors no longer open circuit breakers.
- **llm**: unchanged metadata repeated on streamed chunks no longer consumes the output budget. New metadata and output remain bounded.
- **media**: SRT and WebVTT parsing rejects cue timestamps with minutes or seconds above 59, so a parsed track always serializes to timestamps that parse again.
- **messaging/nats/jetstream**: stopping `Consume` no longer strands messages from its current fetch until `AckWait`. It finishes the fetch (at most `FetchWait`) and naks every unhandled message, so other consumers get them promptly.
- **security**: an endpoint policy now accepts DNS answers of up to 64 addresses, checks every one, and tries at most 16 per dial. CDN hosts such as Docker Hub's blob CDN, which return more than 16 addresses on Linux, are no longer refused.
- **storage/s3**: response headers share the existing ten-second request budget instead of timing out at two seconds while storage commits a write. Earlier caller deadlines, connection bounds and no-retry behavior remain unchanged.
- **ci**: pull requests that only change docs now report `CI Status` instead of waiting for it forever.
- **tooling**: `make replace-sync` adds local `replace` lines for intra-repo modules reached through other modules, so `go mod tidy` no longer needs unpublished versions.
- **ci**: the Dependabot tidy workflow passes the branch name through an environment variable instead of inline script text.
- **database/migration**: a canceled migration no longer lets `database/sql` close the pinned connection from its own goroutine while the session still unlocks it, which could panic with a nil connection. PostgreSQL schema grants use `Session.Transaction` for the same reason.
- **fs**: harden ZIP and tar extraction path validation.
- **logging**: replace duplicate scoped attributes and preserve valid trace identifiers during masking.
- **workload**: `ParseMemory` and `ParseCPU` reject values that overflow `int64`, and `ParseCPU` rejects negative, `NaN` and infinite values instead of returning a wrong number.
- **git/cli**: git acts on the backend's repository even when the process inherits `GIT_DIR`, `GIT_INDEX_FILE` or other repository variables, as inside a Git hook.
- **tooling**: Git hooks and `make` targets no longer pass repository variables to tests and tools, so test fixtures cannot rewrite the repository that runs the hook.
- **bootstrap**: prevent readiness races during shutdown and preserve cancellation during startup and operator tasks.
- **bootstrap**: protect reserved routes from fallback handling and isolate admin tests from ambient proxies.
- **server**: close idle pre-request connections during drain and return safe errors when response encoding fails.
- **connect/client**: preserve timeout, retry, and transport-failure semantics across stream setup and cleanup.
- **sse**: clear per-frame write deadlines so quiet HTTP/2 streams remain healthy.
- **database**: close failed connection attempts and bound retries through the shared resilience policy.

## [0.3.0-alpha.1] - 2026-08-25

### Added

- **discovery**: shared load-balancing strategies, tracked connection load, and lifecycle-owned service registration.
- **grpc**: lossless application-error mapping and an in-memory client/server test harness.
- **sse**: bounded typed events with replay and slow-subscriber isolation.
- **component**: bounded concurrent startup, lifecycle timeouts, lazy construction, and health helpers.
- **resilience**: retry presets, elapsed-time budgets, and validated resilience configuration.
- **observability**: validated HTTP and gRPC OTLP exporter selection.
- **security / util**: canonical authentication schemes and constant-time comparison.

### Changed

- **component**: default startup budgets bound components without caller deadlines.
- **mcp**: SDK 1.7.0 and hardened interactive tools support multi-round-trip protocol requests; standalone requests remain limited to older clients.

### Security

- **toolchain**: Go 1.26.6 resolves standard-library vulnerability findings.
- **dependencies**: approved CC0-1.0 licensing for BLAKE3.

### Fixed

- **workload/docker**: deterministic cancellation while waiting for containers.
- **release**: propagate publish failures, verify a clean worktree, and use pinned Go and Toven versions.

## [0.2.0-alpha.1] - 2026-07-19

### Added

- **dataset**: generic streaming collection with bounded workers, validation, resumable manifests, and record and blob sources.
- **mcp**: prompts, resources, subscriptions, sampling, elicitation, progress, and audit support.
- **mcp**: protected Streamable HTTP with origin validation and optional bearer authentication.
- **ai / llm**: validated raw-JSON extensions and bounded streaming tool arguments.
- **inference**: shared, cancellation-aware completion streaming for TGI and vLLM.
- **cli**: terminal themes, rendering, progress, prompts, signal handling, and bounded live output.
- **codec**: typed JSON/TOML encoding, value merging, and bounded framing.
- **fs**: confined paths, temporary resources, atomic writes, permissions, and metadata.
- **registry / di**: shared typed registries and type-safe dependency keys.
- **bench / ci**: broader benchmark coverage and cross-module performance comparisons.
- **docs**: project documentation index and sibling-project references.

### Breaking Changes

- **ai / llm / tool**: raw JSON and typed structured results replace untyped payload maps.
- **tool**: validate input before side effects and require approval for destructive operations.
- **mcp**: typed, hardened server APIs support stdio and Streamable HTTP; standalone SSE is removed.
- **logging / stream**: canonical package names replace `logger` and `pipeline`.
- **logging / version**: injected registries and immutable defaults replace mutable global state.
- **errors / schema**: generic resource errors and bounded schema compilation and validation.
- **auth / tool / workload / llm / storage / discovery**: registry operations return errors rather than overwriting or panicking.
- **di / auth/authctx / server/middleware / agent**: remove runtime panic-oriented convenience APIs.

### Internal

- **registries**: first-party implementations share the lightweight named-registry owner.
- **security**: document the time-limited, unreachable OpenPGP advisory exception and remove stale Docker suppressions.

### Security

- **coverage**: enforce security-module, patch, and no-regression gates.
- **fuzzing**: discover and exercise fuzz targets across modules.
- **ci**: add Go compatibility, PR-title, and dependency-license checks with pinned actions and least-privilege jobs.
- **release**: publish checksums, SBOMs, signatures, and build provenance.

## [0.2.0] - 2026-04-25

> Historical development baseline. Its tags were removed before the prerelease line began.

### Added

- **workload / llm**: explicit factory and dialect registries.
- **bootstrap**: injectable startup-summary output.
- **messaging**: broker-independent interfaces, managed consumption, routing, batching, metrics, and error classification.
- **messaging**: provider bridges, deduplication, circuit-breaking middleware, and in-memory test support.
- **bench**: dataset-driven evaluation, run storage, comparisons, and sample-level results.
- **bench**: classification, probability, ranking, regression, and matching metrics.
- **bench**: structured reports, visualizations, and storage-provider integration.
- **provider**: composable sinks with fan-out, adaptation, observation, and middleware.
- **ci / governance**: workspace configuration, ownership documents, dependency updates, and security-reporting guidance.
- **tests / docs**: broader examples, package documentation, lifecycle tests, and allocation-aware benchmarks.

### Breaking Changes

- **workload / llm / storage / discovery**: explicit injected registries replace global registration and import-time setup.
- **di**: generic resolution replaces untyped runtime convenience methods.
- **config**: structured warning attributes replace formatted warnings and returned warning lists.
- **bootstrap**: startup summaries write through an injected writer.
- **server/middleware**: authentication construction returns errors; invalid credentials are rejected by default.
- **server/middleware**: simplify tenant-context access and remove redundant helpers.
- **messaging**: broker-independent interfaces replace the Kafka-only module; Kafka adapters move under `messaging/kafka`.

### Security

- **ci**: per-module vulnerability scans, multi-OS tests, race/shuffle checks, fuzz smoke tests, and Go-version consistency.
- **lint**: stronger error, concurrency, SQL cleanup, and shadowing checks.
- **gosec**: replace the global TLS-verification exclusion with documented, site-specific exceptions.

## [0.1.5] - 2026-03-01

### Added

- **llm**: configurable dialect-based completion and streaming adapters with structured-output helpers.
- **provider**: a shared interface for request-response and streaming providers.
- **httpclient**: streaming multipart uploads and REST provider integration.
- **httpclient/rest**: shared error classification helpers.
- **tests / docs**: adapter, streaming, multipart, and provider coverage with a layered composition guide.

## [0.1.4] - 2026-03-01

### Added

- **github / docs**: review ownership, issue and PR templates, conduct and security policies, and adapter guides.
- **kafka**: provider adapters, error translation, message conversion, and test doubles.
- **process**: subprocess lifecycle with timeouts and graceful termination.
- **provider / redis / storage**: shared health reporting and component identification.
- **httpclient / database / grpc**: lifecycle-managed adapters and simplified clients.
- **security/tlstest**: reusable TLS certificate fixtures.
- **tests**: broader security, logging, tracing, process, resilience, SSE, versioning, Kafka, and HTTP coverage.

### Changed

- **httpclient**: align adapter composition and request handling with provider contracts.
- **redis / storage / kafka**: consistent component naming.
- **docs**: clearer contribution, fixture, and pipeline guidance.

### Fixed

- **discovery**: align its Go version with the workspace.

## [0.1.2] - 2026-02-24

### Added

- **provider**: typed state storage, TTL-backed memory state, and stateful execution.
- **provider**: composable logging, metrics, and tracing middleware.
- **redis**: typed provider state and JSON helpers.
- **pipeline**: throttling, batching, debouncing, and time-window operators.

### Removed

- **redis/testutil**: the incompatible raw-client test helper.

### Changed

- **ci**: dynamic module discovery, parallel checks, and tidy verification.

## [0.1.1] - 2026-02-23

### Changed

- **dependencies**: update inter-module versions and local replacement directives.

## [0.1.0] - 2024-05-22

### Changed

- **errors**: improve documentation and coverage; internal errors are non-retryable by default.
- **core**: consolidate foundational packages in the root module.
- **component / config / server**: simplify public type names.
- **resilience**: make execution context-first.
- **apis**: align configuration passing with pointer-based conventions.
