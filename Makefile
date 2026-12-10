.PHONY: ui-build ui-check companion companion-run companion-test companion-preview companion-e2e companion-e2e-live build test test-short test-race ci-local opencode-hooks-test wasm-test test-shell size-check size-growth-check size-budget changelog release-prepare release-check release-check-changelog release-verify bench bench-commands coverage coverage-html lint fmt fmt-check vet preflight tools tools-lefthook doctor-dev hooks install clean site-generate site-check site-build site-test site-serve site-clean site-og playground-build playground-serve playground-clean

BIN := agnostic-ai
PKG := ./cmd/agnostic-ai

# Pinned to match the golangci-lint-action version in
# .github/workflows/ci.yml. Bump both together;
# tests/integration/toolchain_pins_test.go holds them level.
GOLANGCI_LINT_VERSION := v2.15.0
LEFTHOOK_VERSION := v2.2.2
ZOLA_VERSION := 0.23.6

ui-build:
	cd ui && npm ci && npm run bundle

ui-check:
	go test ./ui -run TestBundleMatchesSources -count=1

ifeq ($(shell uname -s),Darwin)
# Match the release minimum. Go's build cache keys on CGO_CFLAGS, so include it there too.
MACOSX_DEPLOYMENT_TARGET ?= 13.0
CGO_CFLAGS ?= -O2 -g
CGO_LDFLAGS ?= -O2 -g
companion companion-test companion-e2e-live: export MACOSX_DEPLOYMENT_TARGET := $(MACOSX_DEPLOYMENT_TARGET)
companion companion-test companion-e2e-live: export CGO_CFLAGS := $(CGO_CFLAGS) -mmacosx-version-min=$(MACOSX_DEPLOYMENT_TARGET)
companion companion-test companion-e2e-live: export CGO_LDFLAGS := $(CGO_LDFLAGS) -mmacosx-version-min=$(MACOSX_DEPLOYMENT_TARGET)
endif

# The floating companion is its own Go module (companion/go.mod), so
# Wails stays out of the CLI's dependencies and its binary. It builds for
# the system it runs on; see companion/README.md. Users get it with
# `agnostic-ai companion install`, which on macOS downloads the archives
# scripts/companion-release.sh builds for each release; these targets are
# for working on it.
# private_mac_apis lets the macOS web view draw without a background,
# which has no public API; other systems ignore the tag.
companion:
	cd companion && go build -tags "production private_mac_apis" -trimpath -ldflags="-s -w" -o ../bin/agnostic-companion .

# The companion asks the agnostic-ai built from this checkout.
companion-run: companion build
	AGNOSTIC_AI_BIN="$(CURDIR)/$(BIN)" ./bin/agnostic-companion

companion-test:
	cd companion && go vet . && go test -race . && node --test tests/*.test.js

# The real companion pages in a browser, with fixture data and a reload on
# each edit under companion/frontend. No Wails, server or credentials.
companion-preview:
	node companion/dev/preview.mjs

# The panel's interaction tests in headless Chromium, against the preview.
# npm writes node_modules/.package-lock.json at each install; a newer lock
# file means the modules are stale. E2E_ARGS='-g "name"' runs one test.
companion-e2e:
	cd ui && { { test -f node_modules/.package-lock.json && test ! package-lock.json -nt node_modules/.package-lock.json; } || npm ci; } && { test -n "$$E2E_CHROMIUM_PATH" || npx playwright install chromium; } && npx playwright test --config playwright.companion.config.ts $(E2E_ARGS)

# The companion pages against the companion's own Go handlers and a real
# agnostic-ai serve, in a throwaway home. Needs sqlite3, node and ui/node_modules.
companion-e2e-live:
	companion/dev/live/run.sh

build: ui-check
	go build -trimpath -ldflags="-s -w" -o $(BIN) $(PKG)

test:
	scripts/test-go.sh

test-race:
	scripts/test-go.sh --race

# Skips end-to-end and timing tests for a fast edit loop. CI never uses it.
test-short:
	scripts/test-go.sh --short

# Same target and flags as the linux/amd64 build in .goreleaser.yml, so the
# number matches the published binary.
SIZE_BUILD := GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=0.0.0"

size-check:
	@dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	$(SIZE_BUILD) -o "$$dir/$(BIN)" $(PKG) && \
	scripts/binary-size.sh "$$dir/$(BIN)"

# Sets the upper bound in scripts/binary-size-budget to this build plus
# headroom. A release runs it.
size-budget:
	@dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	$(SIZE_BUILD) -o "$$dir/$(BIN)" $(PKG) && \
	scripts/binary-size.sh --set-budget "$$dir/$(BIN)"

# Folds changes/*.md into CHANGELOG.md [Unreleased] and deletes them. A release runs it.
changelog:
	scripts/changelog-assemble.sh

# Release steps around curation: VERSION=vX.Y.Z, optional DATE=YYYY-MM-DD.
release-prepare:
	scripts/release-prepare.sh $(VERSION) $(DATE)

release-check:
	scripts/release-prepare.sh --check $(VERSION)

release-check-changelog:
	scripts/release-prepare.sh --check-changelog $(VERSION)

release-verify:
	scripts/release-verify.sh $(VERSION)

# Builds BASE (default: where this branch left origin/main) from its committed
# tree and fails when the working tree's build grows past the allowance.
size-growth-check:
	@base="$(BASE)"; [ -n "$$base" ] || base=$$(git merge-base HEAD origin/main) && \
	dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	mkdir "$$dir/base" && git archive "$$base" | tar -x -C "$$dir/base" && \
	$(SIZE_BUILD) -o "$$dir/head" $(PKG) && \
	(cd "$$dir/base" && $(SIZE_BUILD) -o "$$dir/base.bin" $(PKG)) && \
	scripts/binary-size.sh --growth "$$dir/head" "$$dir/base.bin" "$$base"

# e2e_test.sh drives the built binary, so build first. docfetch_test.sh
# runs alone: its time limits fail under the load of the parallel run.
test-shell: build
	$(run-shell-tests)

define run-shell-tests
bashunit scripts/docfetch_test.sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/release-channel_test.py
bashunit --parallel scripts/release-notes_test.sh scripts/target-facts_test.sh \
		scripts/install_test.sh scripts/npm-binaries_test.sh scripts/npm-publish_test.sh scripts/companion-release_test.sh scripts/companion-sign_test.sh scripts/release-assets_test.sh scripts/npm-verify-provenance_test.sh scripts/npm-smoke_test.sh scripts/npm-toolchain_test.sh \
		scripts/e2e_test.sh scripts/vendor-watch_test.sh scripts/jev-triage_test.sh scripts/audit-metrics_test.sh \
		scripts/signals-shipped_test.sh scripts/tool-load_test.sh scripts/binary-size_test.sh scripts/changelog-assemble_test.sh \
		scripts/release-prepare_test.sh scripts/release-verify_test.sh \
		scripts/bench-commands_test.sh scripts/test-go_test.sh scripts/go-packages_test.sh scripts/doctor-dev_test.sh scripts/gofmt-on-edit_test.sh scripts/sync-generated_test.sh scripts/verify-issue-features_test.sh
endef

# bench runs the permanent sync-hot-path benchmark suite. It is not part
# of preflight or CI: benchmarks are for local comparison, not pass/fail.
# `-run '^$$'` skips the unit tests so only Benchmark* functions run. See
# docs/internal/benchmarks.md for how to read and extend the suite.
bench:
	go test -timeout 30m -run '^$$' -bench . -benchmem ./...

# bench-commands times every read-only command and a no-op sync end to end
# on the 500-spec benchmark fixture. Local only, like bench.
bench-commands: build
	scripts/bench-commands.sh --bin ./$(BIN)

# The version check runs first because a stale golangci-lint reports the
# mismatch as "export data version N is greater than maximum supported
# version M" against arbitrary untouched files, which costs a contributor
# a diff review before they reach the real cause.
lint:
	@have=$$(golangci-lint version --short 2>/dev/null); \
	want=$(GOLANGCI_LINT_VERSION); want=$${want#v}; \
	if [ -z "$$have" ]; then \
		echo "golangci-lint not found. run 'make tools'."; \
		exit 1; \
	elif [ "$$have" != "$$want" ]; then \
		echo "golangci-lint $$have installed, $$want pinned. run 'make tools'."; \
		exit 1; \
	fi
	golangci-lint run
	cd companion && golangci-lint run

# Git lists the files so gofmt skips ignored folders such as saved audit evidence.
GO_FILES = git ls-files -z -co --exclude-standard -- '*.go' | xargs -0 sh -c 'for f; do [ -f "$$f" ] && printf "%s\0" "$$f"; done' sh | xargs -0

fmt:
	$(GO_FILES) gofmt -w

fmt-check:
	@out=$$($(GO_FILES) gofmt -s -l); if [ -n "$$out" ]; then \
		echo "gofmt issues. run 'make fmt'."; \
		echo "$$out"; \
		exit 1; \
	fi

vet:
	go vet ./...

# golangci-lint already runs govet on this OS. CI vets macOS and Windows
# separately, so a standalone local vet adds no coverage to this gate.
preflight: fmt-check lint test
	@echo "preflight: ok"

# ci-local runs the CI checks that can run on this machine, so a release can
# be cut without waiting on a remote run. It exists because a pull request
# now tests on Linux only (#982): preflight alone no longer approximates CI.
#
# It does not reproduce CI exactly and does not try to. It runs the Go tests
# with -race on this OS alone. It skips the Web client and Companion pages
# jobs (make ui-check only checks the bundle), govulncheck, the VS Code
# package step, the JetBrains buildPlugin step, and the plugin version-bump job, which compares
# a pull request against its merge base. Cut a release from a
# main commit whose own CI run is green across all three platforms; this
# target is what you run before you get there.
#
# The two editor steps need network on a cold machine: npm has to resolve the
# lockfile and the gradle wrapper has to fetch its distribution. Both cache
# after the first run. The JetBrains step also needs Java, so it runs only
# when editors/jetbrains/ differs from its merge base with origin/main, or
# with FORCE_JETBRAINS=1. CI still runs that job when the CLI surfaces the
# plugin calls change.
#
# Each line is the local equivalent of one job, in the workflow's own order.
ci-local: fmt-check test-race build lint
	$(MAKE) opencode-hooks-test
	$(MAKE) wasm-test
	go run ./cmd/schemagen
	git diff --exit-code docs/schemas/config.schema.json
	./$(BIN) lint
	$(run-shell-tests)
	node --test $(SITE_DIR)/static/assets/scripts/*.test.js
	$(MAKE) size-check
	scripts/changelog-assemble.sh --check
	cd editors/vscode && (npm ci || npm install --no-audit --no-fund) && npm test
ifeq ($(SKIP_JETBRAINS),1)
	@echo "ci-local: SKIPPED the JetBrains plugin. This run did NOT gate it."
else
	@base=$$(git merge-base HEAD origin/main 2>/dev/null || true); \
	if [ "$(FORCE_JETBRAINS)" != 1 ] && [ -n "$$base" ] && git diff --quiet "$$base" -- editors/jetbrains/ && \
		[ -z "$$(git ls-files --others --exclude-standard -- editors/jetbrains/)" ]; then \
		echo "ci-local: editors/jetbrains/ unchanged since $$(git rev-parse --short "$$base"), JetBrains plugin not run. FORCE_JETBRAINS=1 runs it."; \
		exit 0; \
	fi; \
	cd editors/jetbrains && { ./gradlew --no-daemon --version >/dev/null || { \
		echo "ci-local: JetBrains Gradle could not start. Check Java and Gradle download access."; \
		echo "  Use SKIP_JETBRAINS=1 only when the JetBrains CI job is covered remotely."; \
		exit 1; }; } && ./gradlew --no-daemon test
endif
	@echo "ci-local: ok"

# The WASM steps of the CI build job. The tests run under Node.
wasm-test:
	@dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	GOOS=js GOARCH=wasm go build -o "$$dir/agnostic-ai.wasm" ./cmd/agnostic-ai-wasm
	GOOS=js GOARCH=wasm go test -exec="$$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./cmd/agnostic-ai-wasm
	GOOS=js GOARCH=wasm go test -exec="$$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./internal/adapters/opencode -run '^TestProjectPermissionBrowserReplaysPlannedRulesWithoutFilesystem$$'
	GOOS=js GOARCH=wasm go test -timeout=30s -count=1 -exec="$$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./internal/adapters/internal/emit -run '^TestMergeTOMLFileBrowserCapturesWithoutFilesystem$$'

# tools installs the developer toolchain pinned to the versions CI uses:
# golangci-lint for make lint and make ci-local, and lefthook for make
# hooks. Idempotent. Run once after cloning, and again whenever the pins
# above bump.
tools: tools-lefthook
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# tools-lefthook installs only lefthook, for setups that need the Git hooks
# but not the linter, such as cloud agent sessions.
tools-lefthook:
	go install github.com/evilmartians/lefthook/v2@$(LEFTHOOK_VERSION)

# doctor-dev lists each contributor tool with the version found and the
# version wanted, and fails when one is missing or wrong. Run it before a
# long check such as ci-local.
doctor-dev:
	@SKIP_JETBRAINS=$(SKIP_JETBRAINS) scripts/doctor-dev.sh

# hooks installs the lefthook git hooks defined in lefthook.yml. Run
# once after cloning. Requires `make tools` first. lefthook 2 refuses to
# install while core.hooksPath points elsewhere, which a linked worktree
# hits: `lefthook install --reset-hooks-path` unsets it.
hooks:
	lefthook install

coverage:
	go test -coverpkg=./internal/...,./cmd/... -coverprofile=coverage.out ./...
	@go tool cover -func=coverage.out | tail -1

coverage-html: coverage
	go tool cover -html=coverage.out -o coverage.html
	@echo "Open coverage.html in your browser."

install:
	go install $(PKG)

clean:
	rm -f $(BIN) coverage.out coverage.html
	rm -rf dist/

# Static site (docs/site/). Zola owns templates, content, feeds, and aliases.
# The sitemap is written after Zola so its lastmod values can come from Git.
SITE_DIR := docs/site
SITE_OUTPUT_DIR := _site

site-generate:
	go run ./cmd/sitegen

define require-zola
@have=$$(zola --version 2>/dev/null); \
	want="zola $(ZOLA_VERSION)"; \
	if [ "$$have" != "$$want" ]; then \
		echo "$$want required, found $${have:-nothing}."; \
		exit 1; \
	fi
endef

site-check:
	go run ./cmd/sitegen -check
	$(require-zola)
	zola --root $(SITE_DIR) check --skip-external-links

site-build: site-generate
	$(require-zola)
	zola --root $(SITE_DIR) build --force --minify --output-dir $(abspath $(SITE_OUTPUT_DIR))
	./scripts/build-site-sitemap.sh $(SITE_OUTPUT_DIR)/sitemap.xml
	./scripts/build-llm-docs.sh $(SITE_OUTPUT_DIR)

site-test:
	go run ./cmd/sitegen -check
	go test -count=1 ./cmd/sitegen
	node --test $(SITE_DIR)/static/assets/scripts/*.test.js
	go test -count=1 ./tests/integration -run '^(TestTargetUpdates_|TestSiteDocs_|TestZolaPin_)'

site-serve: site-generate
	$(require-zola)
	$(MAKE) playground-build
	@# Production copies the playground into /playground/ after the site
	@# build; a link that lives only while serving gives the same URL.
	@link=$(SITE_DIR)/static/playground; \
	trap 'rm -f "$$link"' EXIT INT TERM; \
	ln -sfn ../../playground "$$link"; \
	zola --root $(SITE_DIR) serve

site-clean:
	rm -rf _site

site-og:
	./scripts/render-og-image.sh

# WASM playground (docs/playground/). Bundles the WebAssembly entry
# point plus the Go-toolchain wasm_exec.js shim into the static page so
# it can be served straight from GitHub Pages.
PLAYGROUND_DIR := docs/playground

playground-build:
	GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" \
		-o $(PLAYGROUND_DIR)/agnostic-ai.wasm ./cmd/agnostic-ai-wasm
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" $(PLAYGROUND_DIR)/wasm_exec.js
	@printf "playground built. wasm size: "
	@ls -lh $(PLAYGROUND_DIR)/agnostic-ai.wasm | awk '{print $$5}'

playground-serve: site-build playground-build
	mkdir -p $(SITE_OUTPUT_DIR)/playground
	cp -R $(PLAYGROUND_DIR)/. $(SITE_OUTPUT_DIR)/playground/
	@echo "serving playground at http://127.0.0.1:8080/playground/"
	@python3 -m http.server 8080 --directory $(SITE_OUTPUT_DIR)

playground-clean:
	rm -f $(PLAYGROUND_DIR)/agnostic-ai.wasm $(PLAYGROUND_DIR)/wasm_exec.js

opencode-hooks-test:
	cd tests/vendor/opencode && npm ci --ignore-scripts --no-audit --no-fund
	node tests/vendor/opencode/prepare.mjs
