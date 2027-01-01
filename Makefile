# Quality checks from go-agentic-template, adapted to the larger CLI codebase.
GO ?= go
BIN := dist/packdex
DESKTOP_BIN := dist/packdex-desktop
PREFIX ?= $(HOME)/.local
DESTDIR ?=
INSTALL_DIR := $(DESTDIR)$(PREFIX)/bin
ROOT_BUILD_INPUTS := $(shell find cmd internal assets -type f) Makefile go.mod go.sum
DESKTOP_BUILD_INPUTS := $(shell find desktop -type f) $(ROOT_BUILD_INPUTS)
GOLANGCI_LINT ?= golangci-lint
ANTI_SLOP_VERSION ?= v1.4.1
PACKDEX_CACHE_DIR ?= $(shell $(GO) env GOPATH)/cache/packdex
ANTI_SLOP_PLATFORM := $(shell $(GO) env GOOS)-$(shell $(GO) env GOARCH)-$(shell $(GO) env GOVERSION)-cgo$(shell $(GO) env CGO_ENABLED)
ANTI_SLOP_CACHE_DIR := $(PACKDEX_CACHE_DIR)/anti-slop/$(ANTI_SLOP_VERSION)-$(ANTI_SLOP_PLATFORM)
ANTI_SLOP_BIN := $(ANTI_SLOP_CACHE_DIR)/antislop$(if $(filter windows,$(shell $(GO) env GOOS)),.exe,)
# The standalone analyzer runs every rule; disable the two opt-ins Packdex has
# intentionally left off and keep the configured fullstructcomp threshold.
ANTI_SLOP_FLAGS := -errsemantics=false -separategotwant=false -fullstructcomp.min=3
COVERAGE_FILE := coverage.out
COVERAGE_MIN ?= 80
TEST_LOG := dist/test.log
# RACE_OPTIONS is passed as GORACE to race-instrumented test runs. The race
# runtime's default atexit_sleep_ms is 1000ms; 100ms retains a short window for
# background goroutines while avoiding most per-process exit overhead. The fake
# programs that tests start use 0ms (see internal/testenv). race-selftest checks that race reports still fail.
RACE_OPTIONS ?= atexit_sleep_ms=100
# The caller's GORACE is kept; for an option set in both, the last one wins.
# GORACE is not part of Go's test cache key: after changing either, run with
# GOFLAGS=-count=1, as CI does.
RACE_ENV = $(strip $(GORACE) $(RACE_OPTIONS))
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)
# Parallelism. JOBS is the outer `make check` fan-out (default 3). TEST_PROCS is
# `go test -p` inside the race+coverage run (default 4). LINT_PROCS is
# `golangci-lint --concurrency` (default 4). Override per run, e.g.
#   make check JOBS=3 TEST_PROCS=6 LINT_PROCS=3
JOBS ?= 3
TEST_PROCS ?= 4
LINT_PROCS ?= 4
# Group the output of parallel jobs where make supports it (not macOS make 3.81).
SYNC := $(if $(filter output-sync,$(.FEATURES)),--output-sync=target)
# Fuzz duration per target (used by `make fuzz` and CI).
FUZZTIME ?= 10s
# Finds committed credentials; .gitleaks.toml has the rules.
GITLEAKS := $(GO) run github.com/zricethezav/gitleaks/v8@v8.30.1
# `make check` scans the branch history for secrets by default. CI sets this to 0
# for the quality job because a dedicated secrets job already runs the selftest
# and the full-history scan (fetch-depth: 0) — same guarantee, no duplicate work.
CHECK_SECRETS ?= 1
CHECK_SECRET_TARGET := $(if $(filter 1,$(CHECK_SECRETS)),secrets,)
# Each of these packages needs COVERAGE_MIN on its own.
COVERED_PACKAGES := ./internal/app/... ./internal/cli/... ./internal/model/... \
	./internal/platform/... ./internal/catalog/... ./internal/manifest/... ./internal/lock/... \
	./internal/httpx/... ./internal/jar/... ./internal/fetch/... ./internal/license/... \
	./internal/loader/... ./internal/resolve/... ./internal/install/... ./internal/pkgio/... ./internal/userconfig/... \
	./internal/secrets/... ./internal/site/... ./internal/workspace/... \
	./internal/launcher ./internal/launcher/prism ./internal/launcher/pandora \
	./internal/launcher/cmdlauncher ./internal/gameopts ./internal/server/... ./internal/memory ./internal/sysmem \
	./internal/java ./internal/installer ./internal/crash ./internal/game ./internal/testenv
GO_DIRS := cmd internal scripts skills tests

.PHONY: check check-fast check-desktop fix format format-check vet lint lint-go anti-slop-bin test test-coverage fuzz build desktop-build install uninstall icon run audit secrets secrets-staged secrets-selftest race-selftest skill skill-check hooks-install clean

# Build once into a Go-user cache shared by this user's worktrees. The cache key
# includes platform, toolchain, cgo mode and the pinned analyzer version.
anti-slop-bin:
	@set -eu; \
	if [ ! -x '$(ANTI_SLOP_BIN)' ]; then \
	  mkdir -p '$(ANTI_SLOP_CACHE_DIR)'; \
	  tmp="$$(mktemp -d '$(ANTI_SLOP_CACHE_DIR)/.build.XXXXXX')"; \
	  trap 'rm -rf "$$tmp"' 0; \
	  GOBIN="$$tmp" $(GO) install github.com/JacobJNilsson/anti-slop-go/cmd/antislop@$(ANTI_SLOP_VERSION); \
	  mv "$$tmp/antislop$(if $(filter windows,$(shell $(GO) env GOOS)),.exe,)" '$(ANTI_SLOP_BIN)'; \
	fi

# The parts are independent. Tests run once: test-coverage is the race run.
# Set CHECK_SECRETS=0 when a dedicated secrets job already covers the scan.
check:
	@$(MAKE) --no-print-directory -j$(JOBS) $(SYNC) format-check vet lint-go test-coverage build $(CHECK_SECRET_TARGET) skill-check race-selftest check-desktop

# Fast local feedback. NOT a substitute for `make check`: no lint, no race, no
# coverage gate, no build, no secrets scan, no skill check.
check-fast: format-check
	$(GO) vet ./...
	$(GO) test ./...

# The desktop app is its own Go module, which the root ./... does not reach.
check-desktop: anti-slop-bin
	@unformatted="$$(cd desktop && find . -type f -name '*.go' -exec gofmt -l {} +)"; \
	if [ -n "$$unformatted" ]; then \
	  printf 'Desktop files need gofmt:\n%s\n' "$$unformatted"; exit 1; \
	fi
	cd desktop && $(GO) vet ./...
	cd desktop && $(GOLANGCI_LINT) run --config $(abspath .golangci.yml) --concurrency $(LINT_PROCS) ./...
	cd desktop && $(GO) vet -vettool='$(ANTI_SLOP_BIN)' $(ANTI_SLOP_FLAGS) ./...
	cd desktop && GORACE='$(RACE_ENV)' $(GO) test -race ./...
	cd desktop && $(GO) tool mygo vet .
	@set -eu; tmp="$$(mktemp -d)"; trap 'rm -rf "$$tmp"' EXIT; \
	cd desktop; \
	$(GO) build -trimpath -o "$$tmp/packdex" .; \
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -o "$$tmp/packdex-linux-amd64" .; \
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -trimpath -o "$$tmp/packdex-darwin-amd64" .; \
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -o "$$tmp/packdex-darwin-arm64" .; \
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -o "$$tmp/packdex-windows-amd64.exe" .

fix: format

format:
	@find $(GO_DIRS) -type f -name '*.go' -exec gofmt -w {} +
	@cd desktop && find . -type f -name '*.go' -exec gofmt -w {} +

format-check:
	@unformatted="$$(find $(GO_DIRS) -type f -name '*.go' -exec gofmt -l {} +)"; \
	if [ -n "$$unformatted" ]; then \
	  printf 'Files need gofmt:\n%s\n' "$$unformatted"; exit 1; \
	fi

# Lint all packages with stock golangci-lint and run anti-slop-go separately
# as a cached standalone go/analysis tool. `vet` covers standard analyzers too.
vet:
	$(GO) vet -tags live ./...

lint-go: anti-slop-bin
	@command -v $(GOLANGCI_LINT) >/dev/null 2>&1 || { \
	  echo 'golangci-lint v2.15.0 is required'; exit 1; \
	}
	$(GOLANGCI_LINT) run --concurrency $(LINT_PROCS) --build-tags live ./...
	$(GO) vet -tags live -vettool='$(ANTI_SLOP_BIN)' $(ANTI_SLOP_FLAGS) ./...

lint: vet lint-go

test:
	GORACE='$(RACE_ENV)' $(GO) test -race ./...

test-coverage:
	@mkdir -p dist
	@echo '$(GO) test -race -covermode=atomic ./...'
	@GORACE='$(RACE_ENV)' $(GO) test -race -p $(TEST_PROCS) -covermode=atomic -coverprofile=$(COVERAGE_FILE) ./... >$(TEST_LOG) 2>&1; \
	  status=$$?; cat $(TEST_LOG); exit $$status
	@gated="$$($(GO) list $(COVERED_PACKAGES))" && \
	  awk -v min=$(COVERAGE_MIN) -v gated="$$gated" -f scripts/covergate.awk $(TEST_LOG)

fuzz:
	sh scripts/fuzz.sh $(FUZZTIME)

dist:
	@mkdir -p dist

$(BIN): $(ROOT_BUILD_INPUTS) | dist
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $@ ./cmd/packdex

$(DESKTOP_BIN): $(DESKTOP_BUILD_INPUTS) | dist
	cd desktop && $(GO) build -trimpath -o ../$(DESKTOP_BIN) .

build: $(BIN)

desktop-build: $(DESKTOP_BIN)

install: build desktop-build
	install -d '$(INSTALL_DIR)'
	install -m 0755 '$(BIN)' '$(INSTALL_DIR)/packdex'
	install -m 0755 '$(DESKTOP_BIN)' '$(INSTALL_DIR)/packdex-desktop'
	sh scripts/desktop-entry.sh install '$(PREFIX)' '$(DESTDIR)'

uninstall:
	rm -f '$(INSTALL_DIR)/packdex' '$(INSTALL_DIR)/packdex-desktop'
	sh scripts/desktop-entry.sh remove '$(PREFIX)' '$(DESTDIR)'

# Make the copies of assets/icon.svg that the desktop app and the docs use.
icon:
	cd desktop && $(GO) run ./internal/brand/gen ..

run:
	$(GO) run -ldflags '$(LDFLAGS)' ./cmd/packdex

audit:
	@command -v govulncheck >/dev/null 2>&1 || { \
	  echo 'govulncheck is required: https://go.dev/doc/tutorial/govulncheck'; exit 1; \
	}
	govulncheck ./...

# The history of this branch. Values are redacted.
secrets:
	$(GITLEAKS) git --redact --no-banner --verbose --log-opts=HEAD .

# What `git commit` is about to record.
secrets-staged:
	$(GITLEAKS) git --staged --redact --no-banner --verbose .

secrets-selftest:
	sh scripts/secrets-selftest.sh $(GITLEAKS)

# Verifies ordinary concurrent race detection remains enabled under RACE_OPTIONS.
# It does not prove that races first occurring during the exit grace period are caught.
race-selftest:
	sh scripts/race-selftest.sh '$(RACE_ENV)'

# The agent skill in skills/packdex is generated from the --help text. `build`
# does not update it: `check` would then hide an outdated one. `skill` builds
# packdex itself; `skill-check` reuses the binary that `check` builds anyway.
skill:
	GO='$(GO)' sh scripts/skill.sh

skill-check: build
	GO='$(GO)' sh scripts/skill.sh --check $(BIN)

hooks-install:
	git config --local core.hooksPath .githooks

clean:
	rm -rf dist completions $(COVERAGE_FILE) custom-gcl
