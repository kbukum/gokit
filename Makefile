.PHONY: all build test test-integration test-coverage lint vet fmt tidy update update-go check check-fast test-affected structure \
       replace-sync replace-check \
       clean help release-plan release-status release-readiness release-tag \
       release-publish-dry-run release-publish list-tags release-dry ci ci-test ci-lint ensure-act toven-canary module-index release-bump examples \
       consumer-check fuzz fuzz-plan vuln licenses tidy-check actionlint \
       tools tool-govulncheck tool-go-licenses tool-actionlint tool-gremlins hooks quality guard-test script-test changelog-check \
       markdown-check zizmor secrets tools-audit mutation

GOMOD := ./gomod.sh
AUTH_HOST_ARGS ?=

# Pinned tools live in .tools/ (`make tools`) and shadow global installs.
TOOLS_DIR := $(CURDIR)/.tools
TOOL_BIN := $(TOOLS_DIR)/bin
TOOL_VENV := $(TOOLS_DIR)/venv/bin
export PATH := $(TOOL_BIN):$(PATH)
# Keep `make test-affected BASE=<ref>` out of the test environment, where config loading would read it.
unexport BASE
# Git exports repository variables (GIT_DIR and friends) to hooks. Recipes must not inherit them:
# they would point tests and tools at the real repository instead of their own directory.
unexport $(shell git rev-parse --local-env-vars 2>/dev/null)
ACTIONLINT_VERSION := v1.7.12
GOVULNCHECK_VERSION := v1.8.0
GO_LICENSES_VERSION := v2.0.1
GREMLINS_VERSION := v0.9.2
# Build Go tools with at least the repository's Go floor, so analyzers can load its packages.
GO_FLOOR := $(shell sed -n 's/^go //p' go.mod 2>/dev/null)
GO_INSTALL := GOBIN="$(TOOL_BIN)" GOTOOLCHAIN=go$(GO_FLOOR)+auto go install
# Modules and root packages whose tests are mutation-tested.
MUTATION_TARGETS := security encryption fs auth authz
# Candidate Toven binary for the read-only self-hosting canary. Defaults to a
# `toven` on PATH; point it at a freshly built binary to dogfood a candidate,
# e.g. `make TOVEN=../toven/target/release/toven toven-canary`.
TOVEN ?= toven
BASE ?= main
FUZZTIME ?= 30s
AUTH_HOST_BINARY := $(CURDIR)/auth/testhost/target/auth-host

# Module flag: pass -m $(M) to gomod.sh when M is set
_M = $(if $(M),-m $(M))

# Workspace flag: pass -w $(W) to gomod.sh when W is set
_W = $(if $(W),-w $(W))

# Domain flag: G=<group> narrows the Toven gates to one `[groups.*]` domain
# from toven.toml (`toven groups` lists them).
_G = $(if $(G),--group $(G))

# Non-empty when a module (M=) or workspace (W=) subset is requested. The
# everyday gates run through Toven (whole workspace, or one domain with G=). M=
# also takes package paths (M=httpclient/rest) and W= switches GOWORK to
# core.go.work/contrib.go.work; Toven selects modules, not packages or
# alternate go.work files, so those subsets use the native gomod.sh path.
_FILTERED = $(strip $(M)$(W))

## Default target
all: check

.PHONY: auth-host-build auth-host auth-integration

## Build the test-only HTTPS host; production auth/server modules never import it.
auth-host-build:
	@mkdir -p auth/testhost/target
	@go build -o auth/testhost/target/auth-host ./auth/testhost/cmd/auth-host

## Run one owned host with explicit TLS, fixture, state and readiness identity flags.
auth-host: auth-host-build
	@auth/testhost/target/auth-host $(AUTH_HOST_ARGS)

## Real production-adapter session and process proof. Docker is required for PostgreSQL.
auth-integration: auth-host-build
	@GOKIT_AUTH_HOST_BINARY="$(AUTH_HOST_BINARY)" go test ./auth/... ./auth/session/database/... ./auth/testhost/... -tags=integration -race -shuffle=on -count=1 -timeout=10m

## Build packages. Unfiltered → Toven (whole workspace or G= domain); M=/W= → native gomod.sh.
build:
ifeq ($(_FILTERED),)
	@$(TOVEN) build $(_G)
else
	@$(GOMOD) cmd "go build" $(_M) $(_W)
endif

## Run tests. Unfiltered → Toven (whole workspace or G= domain); M=/W= → native.
## T=<pattern> passes through as `-run` either way.
test:
ifeq ($(_FILTERED),)
	@$(TOVEN) test $(_G) -- -race -shuffle=on -count=1 $(if $(T),-run $(T))
else
	@$(GOMOD) cmd "go test -race -shuffle=on -count=1 $(if $(T),-run $(T))" $(_M) $(_W)
endif

## Run the integration suite (`//go:build integration`). Unfiltered → Toven over the
## modules that hold integration tests; M=/W= → native. Docker is required.
test-integration: auth-host-build
ifeq ($(_FILTERED),)
	@mods=$$(python3 scripts/integration_modules.py --toven "$(TOVEN)") || exit 1; \
	if [ -z "$$mods" ]; then echo "test-integration: no module holds integration tests" >&2; exit 1; fi; \
	GOKIT_AUTH_HOST_BINARY="$(AUTH_HOST_BINARY)" $(TOVEN) test --no-cache \
	  $$(printf -- '--module %s ' $$mods) \
	  -- -tags=integration -race -shuffle=on -count=1 -timeout=20m $(if $(T),-run $(T))
else
	@GOKIT_AUTH_HOST_BINARY="$(AUTH_HOST_BINARY)" $(GOMOD) cmd "go test -tags=integration -race -shuffle=on -count=1 -timeout=20m $(if $(T),-run $(T))" $(_M) $(_W)
endif

## Fuzz every target for FUZZTIME (default 30s). GROUP=<n> GROUPS=<total> runs one CI shard;
## FUZZ_BASE=<ref> fuzzes only modules affected since that ref.
fuzz:
	@python3 scripts/fuzz.py --toven "$(TOVEN)" $(if $(FUZZ_BASE),--base "$(FUZZ_BASE)") run --fuzztime "$(FUZZTIME)" $(if $(GROUP),--group $(GROUP) --groups $(GROUPS))

## Print the fuzz shard plan as JSON (target count and group list).
fuzz-plan:
	@python3 scripts/fuzz.py --toven "$(TOVEN)" $(if $(FUZZ_BASE),--base "$(FUZZ_BASE)") plan

## Scan every module for known vulnerabilities (govulncheck with reviewed suppressions).
vuln:
	@$(TOVEN) vuln

## Fail on dependency licenses outside the permissive allow-list (needs go-licenses).
licenses:
	@./scripts/check-licenses.sh

## Run tests with coverage. Unfiltered → Toven's coverage gate (G= narrows it); M=/W=/T= → native.
## Toven's coverage gate has no `-run` selector, so a T=<pattern> request must take
## the native branch that applies it rather than silently covering the whole workspace.
test-coverage:
ifeq ($(strip $(_FILTERED)$(T)),)
	@$(TOVEN) coverage $(_G)
else
	@$(GOMOD) cmd "go test -race -coverprofile=coverage.out -covermode=atomic $(if $(T),-run $(T))" $(_M) $(_W)
endif

## Run linter. Unfiltered → Toven (G= narrows it); M=/W= → native gomod.sh.
lint:
ifeq ($(_FILTERED),)
	@$(TOVEN) lint $(_G)
else
	@$(GOMOD) cmd "golangci-lint run" $(_M) $(_W)
endif

## Run go vet (Toven's `check` task). Unfiltered → Toven (G= narrows it); M=/W= → native.
vet:
ifeq ($(_FILTERED),)
	@$(TOVEN) check $(_G)
else
	@$(GOMOD) cmd "go vet" $(_M) $(_W)
endif

## Format code. Unfiltered → Toven's `format` task; M=<module> → native gofmt.
fmt:
ifdef M
	@echo "==> Formatting $(M)..."
	@gofmt -s -w $(M)
	@echo "✓ Formatted"
else
	@$(TOVEN) format
endif

## Tidy modules. Unfiltered → Toven's `tidy-fix` (mutating); M=/W= → native.
tidy:
ifeq ($(_FILTERED),)
	@$(TOVEN) tidy-fix
else
	@$(GOMOD) tidy $(_M) $(_W)
endif

## Fail when any go.mod/go.sum is untidy, printing the diff (read-only; used by CI).
tidy-check:
	@$(TOVEN) run tidy

## Lint GitHub Actions workflows, including their run: scripts through shellcheck, as CI does.
actionlint: tool-actionlint
	@command -v shellcheck >/dev/null || { echo "error: shellcheck is required to check run: scripts (install: brew install shellcheck, or apt-get install shellcheck)" >&2; exit 1; }
	@$(TOOL_BIN)/actionlint

## Install every pinned repository tool into .tools/ (needs Go, Node.js and Python 3).
tools: tool-govulncheck tool-go-licenses tool-actionlint tool-gremlins
	@python3 -m venv "$(TOOLS_DIR)/venv"
	@$(TOOL_VENV)/pip install --quiet --disable-pip-version-check --require-hashes -r scripts/requirements.txt
	@npm ci --prefix scripts/markdown --ignore-scripts --no-audit --no-fund
	@scripts/install-tools.sh "$(TOOL_BIN)"

tool-govulncheck:
	@$(GO_INSTALL) golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

tool-go-licenses:
	@$(GO_INSTALL) github.com/google/go-licenses/v2@$(GO_LICENSES_VERSION)

tool-actionlint:
	@$(GO_INSTALL) github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION)

tool-gremlins:
	@$(GO_INSTALL) github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION)

## Install tools and the Git hooks in .pre-commit-config.yaml.
hooks: tools
	@$(TOOL_VENV)/pre-commit install --install-hooks

## Repository checks that are not Go builds or tests; CI's "Repository checks" job runs this.
quality: guard-test script-test changelog-check markdown-check actionlint zizmor secrets tools-audit

## Test the agent pre-tool guard hook.
guard-test:
	@python3 .github/hooks/test_guard.py

## Test the CI helper scripts (needs Toven).
script-test:
	@TOVEN="$(TOVEN)" $(TOOL_VENV)/python -m pytest -q scripts/test_govulncheck.py scripts/test_module_replaces.py \
		scripts/test_fuzz.py scripts/test_integration_modules.py
	@TOVEN="$(TOVEN)" $(TOOL_VENV)/python -m unittest discover -s scripts -p test_validation.py

changelog-check:
	@./scripts/check_changelog_unreleased.sh

## Markdown lint plus an offline link and anchor check.
markdown-check:
	@scripts/markdown/node_modules/.bin/markdownlint-cli2
	@$(TOOL_BIN)/lychee --offline --include-fragments=full --hidden --no-progress \
		--exclude-path '(^|/)(node_modules|target|\.tools|\.git|tmp)/' '**/*.md'

## Audit workflows, the composite action, Dependabot and pre-commit config. GH_TOKEN enables online audits.
zizmor:
	@$(TOOL_VENV)/zizmor --no-progress .

## Scan the full Git history for secrets.
secrets:
	@$(TOOL_BIN)/gitleaks git --redact --no-banner .

## Audit the pinned tool dependencies (npm and Python) for known vulnerabilities.
tools-audit:
	@npm audit --prefix scripts/markdown --audit-level=moderate
	@$(TOOL_VENV)/pip-audit --require-hashes --disable-pip -r scripts/requirements.txt

## Mutation-test security-relevant code (scheduled in CI, never gating). M=<target> narrows it.
mutation: tool-gremlins
	@set -e; for target in $(or $(M),$(MUTATION_TARGETS)); do \
		echo "==> mutation: $$target"; \
		if [ -f "$$target/go.mod" ]; then (cd "$$target" && $(TOOL_BIN)/gremlins unleash); \
		else $(TOOL_BIN)/gremlins unleash "./$$target"; fi; \
	done

## Update dependencies (M=<module>, W=core|contrib)
update:
ifeq ($(_FILTERED),)
	@$(TOVEN) update
	@$(TOVEN) tidy-fix
else
	@$(GOMOD) update $(_M) $(_W)
endif

## Sync intra-repo replace directives so every gokit require resolves locally.
## Keeps `go mod tidy` working against unpublished versions during a release bump.
replace-sync:
	@$(GOMOD) replace-sync

## Verify the intra-repo replace graph is complete (read-only; used by CI).
replace-check:
	@$(GOMOD) replace-sync --check

## Update Go version across modules (usage: make update-go VERSION=1.27.4 [W=core|contrib])
update-go:
	@[ -n "$(VERSION)" ] || (echo "Error: VERSION is required. Usage: make update-go VERSION=1.27.4" && exit 1)
	@$(GOMOD) update-go $(VERSION) $(_W)

## Preview the release plan: selected modules, versions, tags, and order (read-only)
release-plan:
	@$(TOVEN) release plan

## Report release status: policies, declared versions, tags, published versions (read-only)
release-status:
	@$(TOVEN) release status

## Fail-closed release go/no-go checks (read-only)
release-readiness:
	@$(TOVEN) release readiness

## Phase 1 — bump: rewrite every module's version + inter-module dependency floors
## (the lock-step `require github.com/kbukum/gokit/<mod> vX.Y.Z` lines) and, where
## configured, roll the CHANGELOG, then STAGE the mutation WITHOUT committing.
## Run it on a clean `main`. Toven never commits, tags, pushes, or publishes here:
## the maintainer rotates the `[Unreleased]` CHANGELOG heading, cuts a
## `release/vX.Y.Z` branch carrying the staged bump, and opens a PR. The signed
## tags are cut by `release-tag` only after that PR merges into `main`.
## Pass SET_VERSION for modules with no prior tag (added since v0.2.0) — it maps
## to `--set-version` (no `v` prefix), e.g. `make release-bump SET_VERSION=0.3.0-alpha.1`
## (workspace-wide) or `SET_VERSION=go:media=0.3.0-alpha.1` (per module).
release-bump:
	@$(TOVEN) release bump $(if $(SET_VERSION),--set-version $(SET_VERSION)) --yes

## Phase 2 — tag (run only after the release-bump PR merges into `main`): create and
## push the signed lock-step module tags on the merged commit. Toven owns tagging
## and commit-derived release notes. (usage: make release-tag [SET_VERSION=0.3.0-alpha.1])
release-tag:
	@$(TOVEN) release tag $(if $(SET_VERSION),--set-version $(SET_VERSION)) --yes

## Mutation-free registry + hosted-Release rehearsal (read-only)
## (usage: make release-publish-dry-run [SET_VERSION=0.3.0-alpha.1])
release-publish-dry-run:
	@$(TOVEN) release publish --dry-run $(if $(SET_VERSION),--set-version $(SET_VERSION))

## Authoritative release: tag, push, and create the hosted GitHub Release; the pushed tag then
## triggers .github/workflows/release-artifacts.yml (GoReleaser) to attach source archive + SBOM + signatures.
## Canonical publish is the `Release (publish)` Actions workflow (release.yml, workflow_dispatch); this is the local fallback.
## (usage: make release-publish [SET_VERSION=0.3.0-alpha.1])
release-publish:
	@$(TOVEN) release publish $(if $(SET_VERSION),--set-version $(SET_VERSION)) --yes

## List all version tags
list-tags:
	@echo "==> All version tags:"
	@git tag -l | sort -V

## Read-only Toven self-hosting canary: discover modules and the dependency
## graph, then exercise the mutation-free release previews (status + plan) with
## the candidate Toven binary. Toven owns the authoritative release tag/publish
## path; GoReleaser only attaches supply-chain artifacts to the Toven-created
## Release. The last published line is v0.2.0, so `release status` succeeds and
## `release plan` bumps tagged modules from history; but modules added since
## v0.2.0 declare no version, so a whole-workspace `release plan` fails closed on
## them ("has never been released and declares no version") until an explicit
## `--set-version` is supplied — Toven never invents one. Both that fail-closed
## posture and a fully-succeeding preview are tolerated here; only a failure for
## any other reason fails the canary.
## TOVEN selects the binary (see the TOVEN var).
toven-canary:
	@$(TOVEN) modules
	@$(TOVEN) graph
	@for verb in status plan; do \
	  echo ">> toven release $$verb (mutation-free preview)"; \
	  if out="$$($(TOVEN) release $$verb 2>&1)"; then \
	    printf '%s\n' "$$out"; \
	    echo "release $$verb now succeeds — a release tag is reachable"; \
	  elif printf '%s\n' "$$out" | grep -q 'no reachable release tag'; then \
	    echo "release $$verb fails closed as expected — no reachable release tag before the first Go release"; \
	  elif printf '%s\n' "$$out" | grep -q 'has never been released and declares no version'; then \
	    printf '%s\n' "$$out"; \
	    echo "release $$verb fails closed as expected — a first-release module still needs an explicit --set-version"; \
	  else \
	    printf '%s\n' "$$out"; \
	    echo "error: release $$verb failed for an unexpected reason" >&2; \
	    exit 1; \
	  fi; \
	done

## Release dry-run: build source archive + SBOM + checksums without signing or
## publishing (usage: make release-dry [VERSION=v0.1.0-alpha.1]). Requires
## goreleaser + cyclonedx-gomod on PATH.
release-dry:
	@command -v goreleaser >/dev/null 2>&1 || { echo "Error: goreleaser not found — install with: go install github.com/goreleaser/goreleaser/v2@latest"; exit 1; }
	@command -v cyclonedx-gomod >/dev/null 2>&1 || { echo "Error: cyclonedx-gomod not found — install with: go install github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@latest"; exit 1; }
	@GORELEASER_CURRENT_TAG=$(if $(VERSION),$(VERSION),v0.0.0-dev) goreleaser release --snapshot --clean --skip=sign,publish

## Fast check: build + vet + lint only (no tests) — for rapid iteration
check-fast: build vet lint

## Current diff (committed + staged + unstaged + untracked) and reverse dependents.
test-affected:
	@test -z "$(_FILTERED)" || { echo "test-affected does not accept M/W: use test M= for an explicit subset"; exit 2; }
	@$(TOVEN) test --base "$(BASE)" --no-cache -- -race -shuffle=on -count=1 $(if $(T),-run $(T))

## Run all checks (build + vet + test) — supports M=<module>, W=<workspace>, G=<domain>
check: build vet test

## Check one domain: `make check-<group>` = `make check G=<group>` (build + vet +
## race tests over the group's modules). `toven groups` lists the domains; an
## unknown name fails and lists them.
check-%:
	@$(MAKE) --no-print-directory check G=$*

## Build and vet a consumer module against this checkout; it must replace gokit with this path.
## (usage: make consumer-check CONSUMER=../app/go-services)
consumer-check:
	@test -n "$(CONSUMER)" || { echo "usage: make consumer-check CONSUMER=<module dir>"; exit 2; }
	@scripts/consumer-check.sh "$(CONSUMER)"

## Verify declare-only aggregators (doc.go docs-only) + god-file — advisory, not gating.
## Driven through Toven's `command` ecosystem (`toven run structure`), which shells out
## to scripts/check-structure.sh — one source of truth, invoked by both make and CI.
structure:
	@$(TOVEN) run structure

## Regenerate docs/MODULE-INDEX.md from the discovered modules via Toven's
## `command` ecosystem (`toven run module-index` → scripts/generate-module-index.sh).
module-index:
	@$(TOVEN) run module-index

## Build + vet every example demo (examples/ is a separate, unpublished workspace,
## kept out of the release/coverage gates). Builds each demo module into a throwaway
## dir so no binaries are left behind, keeping the demos compiling so they never rot.
examples:
	@set -e; ws=$(CURDIR)/examples/go.work; \
	for mod in $$(find examples -name go.mod); do \
	  dir=$$(dirname $$mod); \
	  echo "▶ $$dir"; \
	  out=$$(mktemp -d); \
	  ( cd $$dir && GOWORK=$$ws go build -o "$$out/" ./... && GOWORK=$$ws go vet ./... ); \
	  rc=$$?; rm -rf "$$out"; [ $$rc -eq 0 ] || exit $$rc; \
	done

## Clean build artifacts
clean:
	@find . -name "coverage.out" -o -name "coverage.html" | xargs rm -f
	@echo "✓ Cleaned"

## Ensure act is installed (auto-install via go install if missing)
ensure-act:
	@command -v act >/dev/null 2>&1 || { \
		echo "==> act not found, installing via go install..."; \
		go install github.com/nektos/act@latest; \
		echo "✓ act installed"; \
	}
	@command -v docker >/dev/null 2>&1 || { echo "Error: Docker is required but not installed. Please install Docker first." && exit 1; }

## Run full CI pipeline locally (mirrors GitHub Actions)
ci: ensure-act
	@act --secret GITHUB_TOKEN=$$(gh auth token 2>/dev/null) $(ACT_ARGS)

## Run only the check job from CI
ci-test: ensure-act
	@act -j check --secret GITHUB_TOKEN=$$(gh auth token 2>/dev/null) $(ACT_ARGS)

## Run only the lint job from CI
ci-lint: ensure-act
	@act -j lint --secret GITHUB_TOKEN=$$(gh auth token 2>/dev/null) $(ACT_ARGS)

## Show help
help:
	@echo "Usage: make <target> [M=<module>] [T=<test>] [W=core|contrib] [G=<domain>]"
	@echo ""
	@echo "Development:"
	@echo "  make help                     Show this help"
	@echo "  make build    [M=] [W=]       Build packages"
	@echo "  make test     [M=] [T=] [W=]  Run tests"
	@echo "  make test-affected [BASE=]    Current changes and reverse dependents (default main)"
	@echo "  make test-integration [M=] [T=] [W=] Run integration suite (Docker required)"
	@echo "  make test-coverage [M=] [T=] [W=] Race tests with coverage gate"
	@echo "  make fuzz [FUZZTIME=] [FUZZ_BASE=] [GROUP= GROUPS=] Fuzz targets"
	@echo "  make fuzz-plan                Print the fuzz shard plan"
	@echo "  make vuln                     govulncheck every module"
	@echo "  make licenses                 Check dependency licenses"
	@echo "  make lint     [M=] [W=]       Run golangci-lint"
	@echo "  make vet      [M=] [W=]       Run go vet"
	@echo "  make fmt      [M=]            Format code"
	@echo "  make tidy     [M=] [W=]       Run go mod tidy"
	@echo "  make tidy-check               Fail on untidy go.mod/go.sum"
	@echo "  make tools                    Install pinned tools into .tools/"
	@echo "  make hooks                    Install tools and Git hooks"
	@echo "  make quality                  Repository checks: docs, workflows, secrets, scripts"
	@echo "  make actionlint               Lint GitHub Actions workflows"
	@echo "  make mutation [M=]            Mutation-test security-relevant code"
	@echo "  make replace-sync             Sync intra-repo replace directives"
	@echo "  make replace-check            Verify intra-repo replace graph (read-only)"
	@echo "  make update   [M=] [W=]       Update dependencies"
	@echo "  make check-fast [M=] [W=] [G=] Build + vet + lint"
	@echo "  make check    [M=] [W=] [G=]  Build + vet + test"
	@echo "  make check-<domain>           Check one domain (= check G=<domain>; toven groups lists them)"
	@echo "  make clean                    Remove build artifacts"
	@echo ""
	@echo "Guardrails (Toven-driven):"
	@echo "  make structure                Declare-only/god-file guard (advisory)"
	@echo "  make module-index             Regenerate docs/MODULE-INDEX.md"
	@echo "  make examples                 Build + vet the examples/ demo workspace"
	@echo ""
	@echo "Go version:"
	@echo "  make update-go VERSION=<x.y.z> [W=]  Update Go version in go.mod files"
	@echo ""
	@echo "Versioning & Release (Toven owns tag + publish):"
	@echo "  make release-plan              Preview the release plan (read-only)"
	@echo "  make release-status            Report release status (read-only)"
	@echo "  make release-readiness         Fail-closed release go/no-go checks"
	@echo "  make release-bump              Phase 1: stage version + CHANGELOG bump (no commit) for a PR"
	@echo "  make release-tag               Phase 2: create + push signed module tags (after bump PR merges)"
	@echo "  make release-publish-dry-run   Mutation-free registry + hosted-Release rehearsal"
	@echo "  make release-publish           Authoritative release: tag, push, and hosted Release"
	@echo "  make list-tags                 List all version tags"
	@echo ""
	@echo "Local CI (GitHub Actions via act + Docker):"
	@echo "  make ci                        Run full CI pipeline"
	@echo "  make ci-test                   Run only check job"
	@echo "  make ci-lint                   Run only lint job"
	@echo ""
	@echo "Module targeting (M=):"
	@echo "  M=messaging         Target messaging module"
	@echo "  M=httpclient/rest   Target httpclient module, rest package"
	@echo "  M=grpc/client       Target grpc module, client package"
	@echo "  M=security          Target root module, security package"
	@echo ""
	@echo "Domain targeting (G=, a toven.toml group):"
	@echo "  G=transport         Only transport modules"
	@echo ""
	@echo "Workspace targeting (W=):"
	@echo "  W=core              Only core modules"
	@echo "  W=contrib           Only contrib/adapter modules"
	@echo ""
	@echo "Examples:"
	@echo "  make test                            Test everything"
	@echo "  make test M=messaging                Test messaging module"
	@echo "  make test M=httpclient/rest          Test rest subpackage"
	@echo "  make test M=httpclient T=TestClient  Test matching tests in httpclient"
	@echo "  make test W=core                     Test only core modules"
	@echo "  make build W=contrib                 Build only contrib modules"
	@echo "  make lint M=grpc                     Lint grpc module"
	@echo "  make check M=httpclient              Build+vet+test httpclient"
