# gokit Package Map

gokit is a multi-module Go workspace. The **core module** (`github.com/kbukum/gokit`) is light-weight and dependency-thin; **sub-modules** (`github.com/kbukum/gokit/{name}`) bring in heavier dependencies à la carte.

Every package has its own `README.md` with API examples — start there for details.
This file is the bird's-eye index.

## Compatibility

| Go version | gokit version |
| --- | --- |
| 1.27.5+ | current development branch |
| 1.26+ | v0.2.0 |

## Core Packages

| Package | Import | Description |
| --- | --- | --- |
| `errors` | `gokit/errors` | Structured errors with codes, HTTP status mapping, RFC 9457 |
| `config` | `gokit/config` | Configuration loading & validation with `Environment` type, strict mode, change watching, and sinks |
| `logging` | `gokit/logging` | Structured logging on `log/slog`: pluggable handler chain (masking, sampling, per-module levels, context enrichment, OTLP) with a bring-your-own-sink port and context/span helpers |
| `util` | `gokit/util` | Generic helpers — collections, casing, env, hashing, secret redaction, templates |
| `codec` | `gokit/codec` | Pluggable structured-text codecs (JSON, TOML, YAML, …) over a shared value tree |
| `fs` | `gokit/fs` | Local filesystem primitives — safe paths, atomic writes, archives, watching, links, app dirs |
| `version` | `gokit/version` | Build version info + semantic-version parsing and constraint matching |
| `encryption` | `gokit/encryption` | AES-256-GCM / ChaCha20-Poly1305 authenticated encryption for sensitive data |
| `validation` | `gokit/validation` | Struct tag and programmatic validation |
| `di` | `gokit/di` | Type-keyed dependency injection with eager/singleton/transient modes and closeable lifecycle |
| `resilience` | `gokit/resilience` | Circuit breaker, retry, bulkhead, rate limiting |
| `observability` | `gokit/observability` | OpenTelemetry tracing, metrics, health checking |
| `sse` | `gokit/sse` | Server-sent events broadcasting |
| `provider` | `gokit/provider` | Generic provider framework + sink combinators |
| `stream` | `gokit/stream` | Pull-based stream (Throttle, Batch, Debounce, Window) |
| `dag` | `gokit/dag` | DAG execution engine — batch / streaming / cascade |
| `chain` | `gokit/chain` | Sequential chain execution — step piping, progress, cancellation |
| `security` | `gokit/security` | TLS configuration and certificate utilities |
| `process` | `gokit/process` | Subprocess execution with cancellation |
| `worker` | `gokit/worker` | Push-based worker pools with supervision |
| `component` | `gokit/component` | Lifecycle interface (start/stop/health) |
| `bootstrap` | `gokit/bootstrap` | Application startup orchestration & graceful shutdown |
| `hook` | `gokit/hook` | Generic event hook system |
| `cli` | `gokit/cli` | Parser-agnostic terminal-UX toolkit — theme, render, progress, prompt, signal, live |

## Sub-Modules

| Module | Import | Description |
| --- | --- | --- |
| `auth` | `gokit/auth` | Typed principal/credential chain, opaque sessions, JWT/OIDC and password hashing |
| `authz` | `gokit/authz` | Permission checking, wildcard pattern matching |
| `database` | `gokit/database` | Explicit-driver database component — pooling, migrations, health |
| `cache` | `gokit/cache` | Cache abstraction with memory default and opt-in Redis adapter |
| `httpclient` | `gokit/httpclient` | HTTP client with resilience patterns |
| `messaging` | `gokit/messaging` | Transport-agnostic producer/consumer registry with memory default and opt-in Kafka/NATS/RabbitMQ adapters |
| `storage` | `gokit/storage` | Object storage — local + S3-compatible |
| `server` | `gokit/server` | HTTP server (Gin, HTTP/2, middleware stack) |
| `grpc` | `gokit/grpc` | gRPC client config — TLS, keepalive, pooling |
| `discovery` | `gokit/discovery` | Service discovery (Consul + static) |
| `connect` | `gokit/connect` | Connect-Go RPC over HTTP/1.1 |
| `workload` | `gokit/workload` | Docker / Kubernetes workload execution |
| `testutil` | `gokit/testutil` | Component lifecycle & state-management testing |
| `stateful` | `gokit/stateful` | Push-based stateful accumulation |
| `media` | `gokit/media` | Light standalone kit: type/format detection, metadata, cheap image ops |
| `dataset` | `gokit/dataset` | Streaming dataset-collection toolkit — fetch, transform, validate, publish |
| `llm` | `gokit/llm` | LLM chat completion abstraction |
| `inference` | `gokit/inference` | Model-serving runtime adapters — Triton, KServe v2, vLLM, TGI |
| `ai` | `gokit/ai` | Universal AI/ML primitives — value types, sentinel errors, semantic keys |
| `bench` | `gokit/bench` | Evaluation framework — datasets, evaluators, reports |
| `bench/viz` | `gokit/bench/viz` | Pure-Go SVG ROC / confusion / calibration / distribution plots |
| `bench/storage` | `gokit/bench/storage` | Bench storage adapter |
| `agent` | `gokit/agent` | Agentic loop — LLM, tools, context management |
| `tool` | `gokit/tool` | Type-safe tool definitions with auto-generated schemas |
| `schema` | `gokit/schema` | JSON Schema generation from Go types |
| `mcp` | `gokit/mcp` | Model Context Protocol server / client |
| `skill` | `gokit/skill` | SDK-free skill manifests, loading, registry, activation |
| `modelhub` | `gokit/modelhub` | Model metadata from OCI registries, Docker Hub listings and the Hugging Face Hub, GGUF headers, memory estimates |
| `git` | `gokit/git` | Git repository operations — capability interfaces, embedded/CLI backends |
| `embedding` | `gokit/embedding` | Cosine similarity, distance metrics, pooling |
| `vectorstore` | `gokit/vectorstore` | Vector similarity search abstraction |

## Nested Adapter Modules

| Module | Import | Description |
| --- | --- | --- |
| `cache/redis` | `gokit/cache/redis` | Redis cache adapter |
| `database/postgres` | `gokit/database/postgres` | PostgreSQL database driver |
| `database/sqlite` | `gokit/database/sqlite` | SQLite database driver |
| `auth/session/database` | `gokit/auth/session/database` | Opt-in authoritative session persistence with real SQLite/PostgreSQL SQL migrations |
| `llm/providers` | `gokit/llm/providers` | LLM provider adapters |
| `llm/tokenizer/tiktoken` | `gokit/llm/tokenizer/tiktoken` | OpenAI BPE token counter (offline vocab) |
| `llm/tokenizer/huggingface` | `gokit/llm/tokenizer/huggingface` | Hugging Face `tokenizer.json` token counter |
| `messaging/kafka` | `gokit/messaging/kafka` | Kafka messaging adapter |
| `messaging/nats` | `gokit/messaging/nats` | NATS messaging adapter |
| `messaging/rabbitmq` | `gokit/messaging/rabbitmq` | RabbitMQ messaging adapter |
| `storage/gcs` | `gokit/storage/gcs` | Google Cloud Storage adapter |
| `storage/s3` | `gokit/storage/s3` | S3-compatible storage adapter |
| `inference/tgi` | `gokit/inference/tgi` | Text Generation Inference adapter |
| `inference/triton` | `gokit/inference/triton` | Triton inference adapter |
| `inference/vllm` | `gokit/inference/vllm` | vLLM inference adapter |
| `workload/dmr` | `gokit/workload/dmr` | Docker Model Runner model-runtime adapter |
| `workload/lmstudio` | `gokit/workload/lmstudio` | LM Studio model lister and downloader |
| `workload/ollama` | `gokit/workload/ollama` | Ollama model lister |
| `workload/openaicompat` | `gokit/workload/openaicompat` | OpenAI-compatible model lister |
| `vectorstore/qdrant` | `gokit/vectorstore/qdrant` | Qdrant vectorstore adapter |

## Nested Test Utility Modules

| Module | Import | Description |
| --- | --- | --- |
| `connect/testutil` | `gokit/connect/testutil` | ConnectRPC test helpers |
| `auth/testhost` | `gokit/auth/testhost` | Isolated trusted HTTPS auth/Connect/SSE fixture; test-only controls and owned teardown |
| `dag/testutil` | `gokit/dag/testutil` | DAG test helpers |
| `database/testutil` | `gokit/database/testutil` | Database test helpers |
| `discovery/testutil` | `gokit/discovery/testutil` | Discovery test helpers |
| `git/testutil` | `gokit/git/testutil` | Git test helpers |
| `server/testutil` | `gokit/server/testutil` | Server test helpers |
| `storage/testutil` | `gokit/storage/testutil` | Storage test helpers |
| `workload/testutil` | `gokit/workload/testutil` | Workload test helpers |

## Layered Architecture (Foundation → Specialist)

| Group | Packages | Focus |
| --- | --- | --- |
| **Foundation** | errors, config, logging, version, codec, fs | Configuration, logging, errors, encoding, filesystem |
| **Utilities** | util, encryption, validation | Helpers and data validation |
| **Architecture** | di, provider, component, bootstrap, hook | DI, lifecycle, provider pattern, event hooks |
| **Auth & Authz** | auth, authz | Authentication and authorization |
| **Resilience** | resilience, observability | Fault tolerance, tracing, metrics |
| **Data & Flow** | stream, dag, chain, sse, media, stateful, dataset | Streams, DAGs, chains, SSE, media, accumulation, dataset collection |
| **Infrastructure** | database, cache, messaging, storage | Data stores and messaging |
| **Networking** | httpclient | HTTP client with resilience |
| **Transport** | server, grpc, connect, discovery | HTTP, gRPC, service discovery |
| **Execution** | process, workload, worker | Subprocess and container workloads |
| **Testing** | testutil | Component lifecycle testing infrastructure |
| **AI** | ai, llm, inference, agent, tool, mcp, skill, schema, modelhub | LLM orchestration & tooling |
| **Evaluation** | bench, bench/viz, bench/storage | Provider benchmarking |
| **Vectors** | embedding, vectorstore | Embedding & similarity search |
| **Devtools** | git, cli | Git repository operations, terminal UX tooling |

Where each package sits is in [Architecture](ARCHITECTURE.md); the original rationale is [ADR 0001](adr/0001-three-tier-layering.md).

## Multi-Module Versioning

Core and sub-modules are tagged in lock-step. Each sub-module has its own `go.mod` and path-scoped release tag:

```text
v0.3.0-alpha.1                  ← core module
server/v0.3.0-alpha.1           ← server sub-module
database/sqlite/v0.3.0-alpha.1  ← nested sub-module
```

- Consumers pin only the modules they import.
- `toven release` discovers every `go.mod` and creates the complete tag family.
- All modules follow the same [semver](https://semver.org/) release line.

See [`docs/VERSIONING.md`](VERSIONING.md) for the full guide.
